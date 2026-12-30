import util from '@ohos.util';
import { OhosSpeechCall } from './OhosSpeechCall';
import { VoicePcmTap, VoicePcmTapToken } from './VoicePcmTap';

// ArkWeb owns speech detection. Only five complete 20 ms frames from the
// current listening interval may cross the bridge at a time.
export class VoiceFrames {
  private mic: OhosSpeechCall;
  private reply: (op: string, data?: string) => void;
  private cancel: () => void;
  private tap?: VoicePcmTapToken;
  private interval: number = 0;
  private muted: boolean = false;
  private recorded: boolean = false;
  private waiting: boolean = false;
  private partial: Uint8Array = new Uint8Array(3200);
  private filled: number = 0;
  private queue: Uint8Array[] = [];

  constructor(mic: OhosSpeechCall, reply: (op: string, data?: string) => void, cancel: () => void) {
    this.mic = mic;
    this.reply = reply;
    this.cancel = cancel;
  }

  stop(): void {
    VoicePcmTap.clear(this.tap);
    this.tap = undefined;
    this.mic.mute(true);
    this.waiting = false;
    this.partial.fill(0);
    this.filled = 0;
    for (const packet of this.queue) packet.fill(0);
    this.queue = [];
  }

  private frame(tap: VoicePcmTapToken, bytes: Uint8Array): void {
    if (tap !== this.tap) return;
    this.partial.set(bytes, this.filled);
    this.filled += bytes.length;
    if (this.filled !== this.partial.length) return;
    // Match the Android two-second ACK budget. Cancel rather than drop
    // syllables when a frozen renderer cannot consume the next packet.
    if (this.queue.length >= 20) return this.cancel();
    this.queue.push(this.partial);
    this.partial = new Uint8Array(3200);
    this.filled = 0;
    this.flush();
  }

  private flush(): void {
    if (this.waiting) return;
    const packet = this.queue.shift();
    if (!packet) return;
    try {
      const data = new util.Base64Helper().encodeToStringSync(packet);
      this.waiting = true;
      this.recorded = true;
      this.reply('pcm', this.interval + ':' + data);
    } catch (_) {
      this.cancel();
    } finally {
      packet.fill(0);
    }
  }

  canConfirm(serial: number): boolean {
    return !this.tap && this.recorded && !this.muted && serial === this.interval;
  }

  update(op: string, serial: number): void {
    if (op === 'mute' || op === 'unmute') {
      this.muted = op === 'mute';
      if (this.muted) {
        this.recorded = false;
        this.stop();
      }
      this.reply(this.muted ? 'muted' : 'unmuted');
    } else if (op === 'listen' || op === 'idle') {
      if (serial <= this.interval || (this.muted && op === 'listen')) return;
      this.interval = serial;
      this.stop();
      if (op === 'listen') {
        this.recorded = false;
        this.tap = VoicePcmTap.enable('call', serial,
          (tap: VoicePcmTapToken, bytes: Uint8Array): void => this.frame(tap, bytes));
        this.mic.mute(false);
      }
    } else if (op === 'ack' && serial === this.interval && this.waiting) {
      this.waiting = false;
      this.flush();
    }
  }
}
