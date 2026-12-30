import type common from '@ohos.app.ability.common';
import type UIAbility from '@ohos.app.ability.UIAbility';
import type { Channel } from 'libdsh_ark.so';
import { engine } from './Engine';
import { microphoneGranted, requestMicrophone } from './DocumentRecord';
import { OhosSpeechCall } from './OhosSpeechCall';
import { OhosSpeechCallBackground } from './OhosSpeechCallBackground';
import { VoiceFrames } from './VoiceFrames';

class VoiceSession {
  readonly ability: UIAbility;
  readonly id: number;
  private output: (value: string) => void;
  private retired: () => void;
  private mic: OhosSpeechCall;
  private frames: VoiceFrames;
  private task?: OhosSpeechCallBackground;
  private timer?: number;
  private answered: boolean = true;
  private closed: boolean = false;

  constructor(ability: UIAbility, id: number, output: (value: string) => void, retired: () => void) {
    this.ability = ability;
    this.id = id;
    this.output = output;
    this.retired = retired;
    const cancel = (): void => this.end('cancel');
    // The common WebView detector uses the PCM tap, not Flutter's WAV events.
    this.mic = new OhosSpeechCall((): boolean => !this.closed, {
      speechStart: (): void => {}, level: (): void => {}, utterance: (): void => {}, error: cancel
    }, async (): Promise<void> => {});
    this.frames = new VoiceFrames(this.mic, (op: string, data?: string): void => this.reply(op, data), cancel);
  }

  private reply(op: string, data?: string): void {
    this.output(op + ':' + this.id + (data === undefined ? '' : ':' + data));
  }

  async start(background: boolean): Promise<void> {
    try {
      const context = this.ability.context;
      const allowed = await requestMicrophone(context, (): boolean => !this.closed);
      if (this.closed) return;
      if (!allowed) return this.end('denied');
      // Do not admit even the first frame before the page accepts ready.
      const result = await this.mic.start(context, true, 'normal', (): boolean => true);
      if (this.closed) return;
      if (result !== 'ok') return this.end(result === 'permission' ? 'denied' : 'cancel');
      if (background) {
        const task = new OhosSpeechCallBackground(context, (): void => this.end('cancel'));
        this.task = task;
        const granted = await task.start();
        if (this.closed) return;
        if (!granted) return this.end('denied');
        engine?.voiceCall(this.ability, true);
      }
      this.timer = setInterval((): void => this.check(), 5000);
      this.reply('ready');
    } catch (_) {
      this.end('cancel');
    }
  }

  background(): void {
    // A pending OS request never grants permission to leave the foreground.
    if (!this.task || this.timer === undefined) this.end('cancel');
  }

  private check(): void {
    if (this.closed) return;
    if (!this.answered) return this.end('cancel');
    this.answered = false;
    this.reply('check');
    microphoneGranted(this.ability.context).then((granted: boolean): void => {
      if (!granted) this.end('denied');
    }).catch((): void => this.end('cancel'));
  }

  update(op: string, serial: number): void {
    if (op === 'stop') this.end();
    else if (this.timer !== undefined) {
      if (op === 'alive') this.answered = true;
      else if (op === 'confirm') {
        // Upload and submission each need a live permission check. Muting
        // while awaiting the OS retires this check, not the next interval.
        if (!this.frames.canConfirm(serial)) return this.end('cancel');
        microphoneGranted(this.ability.context).then((granted: boolean): void => {
          if (this.closed || !this.frames.canConfirm(serial)) return;
          if (!granted) this.end('denied');
          else this.reply('confirmed', serial.toString());
        }).catch((): void => {
          if (this.frames.canConfirm(serial)) this.end('cancel');
        });
      } else this.frames.update(op, serial);
    }
  }

  end(reason?: string): void {
    if (this.closed) return;
    this.closed = true;
    this.retired();
    if (this.timer !== undefined) {
      clearInterval(this.timer);
      if (this.task) engine?.voiceCall(this.ability, false);
    }
    this.frames.stop();
    this.task?.stop();
    this.mic.stop().catch((): void => {});
    if (reason) this.reply(reason);
  }
}

// An id is unique within one trusted document. A subsequent page may start
// again at 1 but cannot control, or receive events from, the retired session.
export class DocumentVoice implements Channel {
  private static visible?: UIAbility;
  private static active?: VoiceSession;
  private context: common.UIAbilityContext;
  private output: (value: string) => void;
  private session?: VoiceSession;
  private latest: number = 0;

  constructor(context: common.UIAbilityContext, output: (value: string) => void) {
    this.context = context;
    this.output = output;
  }

  static foreground(ability: UIAbility): void {
    const active = DocumentVoice.active;
    if (active && active.ability !== ability) active.end('cancel');
    DocumentVoice.visible = ability;
  }

  static background(ability: UIAbility): void {
    if (DocumentVoice.visible === ability) DocumentVoice.visible = undefined;
    if (DocumentVoice.active?.ability === ability) DocumentVoice.active.background();
  }

  static destroy(ability: UIAbility): void {
    if (DocumentVoice.visible === ability) DocumentVoice.visible = undefined;
    if (DocumentVoice.active?.ability === ability) DocumentVoice.active.end('cancel');
  }

  send(raw: string): boolean {
    const fields = raw.split(':');
    const op = fields[0];
    const id = Number(fields[1]);
    const block = ['listen', 'idle', 'confirm', 'ack'].includes(op);
    const serial = block ? Number(fields[2]) : 0;
    if (!block && !['start', 'foreground', 'mute', 'unmute', 'stop', 'alive'].includes(op)) return false;
    if (!Number.isSafeInteger(id) || id <= 0 || fields[1] !== id.toString() || fields.length !== (block ? 3 : 2) ||
      (block && (!Number.isSafeInteger(serial) || serial <= 0 || fields[2] !== serial.toString()))) return false;
    if (op === 'start' || op === 'foreground') {
      const ability = DocumentVoice.visible;
      if (!ability || ability.context !== this.context || DocumentVoice.active || id <= this.latest) {
        this.output('cancel:' + id);
        return true;
      }
      this.latest = id;
      const call = new VoiceSession(ability, id, this.output, (): void => {
        this.session = undefined;
        DocumentVoice.active = undefined;
      });
      this.session = call;
      DocumentVoice.active = call;
      call.start(op === 'start');
    } else if (this.session?.id === id) {
      this.session.update(op, serial);
    }
    return true;
  }

  close(): void {
    this.session?.end();
  }
}
