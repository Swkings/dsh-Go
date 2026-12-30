import type common from '@ohos.app.ability.common';
import abilityAccessCtrl from '@ohos.abilityAccessCtrl';
import util from '@ohos.util';
import { OhosVoiceRecorder } from './OhosVoiceRecorder';
import { VoiceMicLease, VoiceMicToken } from './VoiceMicLease';
import type { VoiceNotice } from './VoiceTypes';

const MICROPHONE = 'ohos.permission.MICROPHONE';
const INTERRUPTED = 'speech/interrupted';
const INVALID = 'speech/invalid-audio';
const BUSY = 'speech/busy';

export async function microphoneGranted(context: common.UIAbilityContext): Promise<boolean> {
  const grant = await abilityAccessCtrl.createAtManager().checkAccessToken(context.applicationInfo.accessTokenId, MICROPHONE);
  return grant === abilityAccessCtrl.GrantStatus.PERMISSION_GRANTED;
}

export async function requestMicrophone(context: common.UIAbilityContext, current: () => boolean): Promise<boolean> {
  if (VoiceMicLease.permissionOpen) return false;
  VoiceMicLease.permissionOpen = true;
  try {
    if (await microphoneGranted(context)) return true;
    if (!current()) return false;
    const answer = await abilityAccessCtrl.createAtManager().requestPermissionsFromUser(context, [MICROPHONE]);
    if (!current() || answer.permissions.length !== 1 || answer.permissions[0] !== MICROPHONE ||
      answer.authResults.length !== 1 || answer.authResults[0] !== abilityAccessCtrl.GrantStatus.PERMISSION_GRANTED) return false;
    return await microphoneGranted(context);
  } finally {
    VoiceMicLease.permissionOpen = false;
  }
}

interface Request {
  id: string;
  seconds: number;
}

export interface RecordState {
  error: string;
  length: number;
  audio?: string;
}

function result(error: string = '', length: number = 0): RecordState {
  return { error: error, length: length };
}

class Capture {
  id: string;
  recorder?: OhosVoiceRecorder;
  ready: boolean = false;
  stopping: boolean = false;
  wav?: Uint8Array;

  constructor(id: string) {
    this.id = id;
  }
}

// The Ability owns foreground eligibility. Only the document which began a
// recording can stop it or consume its in-memory WAV through a private receipt.
export class DocumentRecord {
  private static visible?: common.UIAbilityContext;
  private static active?: DocumentRecord;
  private context: common.UIAbilityContext;
  private closed: boolean = false;
  private capture?: Capture;

  constructor(context: common.UIAbilityContext) {
    this.context = context;
  }

  static foreground(context: common.UIAbilityContext): void {
    if (DocumentRecord.visible !== context) DocumentRecord.active?.discard();
    DocumentRecord.visible = context;
  }

  static background(context: common.UIAbilityContext): void {
    if (DocumentRecord.visible !== context) return;
    DocumentRecord.visible = undefined;
    DocumentRecord.active?.discard();
  }

  close(): void {
    this.closed = true;
    this.discard();
  }

  private async discard(): Promise<boolean> {
    const capture = this.capture;
    if (!capture) return true;
    this.capture = undefined;
    DocumentRecord.active = undefined;
    capture.wav?.fill(0);
    try {
      await capture.recorder?.cancel();
      return true;
    } catch (_) {
      // The original lease remains held until AudioCapturer.release succeeds.
      return false;
    }
  }

  async execute(action: string, value: string): Promise<RecordState> {
    let request: Request;
    try {
      request = JSON.parse(value) as Request;
      if (typeof request.id !== 'string' || !request.id || !Number.isInteger(request.seconds)) return result(INVALID);
    } catch (_) {
      return result(INVALID);
    }
    if (action === 'record.start') {
      if (request.seconds < 1 || request.seconds > 600) return result(INVALID);
      return this.start(request);
    }
    if (request.seconds !== 0) return result(INVALID);
    const capture = this.capture;
    if (action === 'record.cancel') {
      if (capture?.id !== request.id) return result();
      return result(await this.discard() ? '' : INTERRUPTED);
    }
    if (!capture || capture.id !== request.id) return result(INTERRUPTED);
    if (action === 'record.stop') return this.stop(capture);
    if (action === 'record.take') return this.take(capture);
    return result(INVALID);
  }

  private async start(request: Request): Promise<RecordState> {
    if (this.closed || DocumentRecord.visible !== this.context) return result(INTERRUPTED);
    if (DocumentRecord.active || VoiceMicLease.permissionOpen) return result(BUSY);
    const capture = new Capture(request.id);
    DocumentRecord.active = this;
    this.capture = capture;
    const current = (): boolean => this.capture === capture;
    let failure = BUSY;
    try {
      await VoiceMicLease.retryRetiredDictation();
      if (!current()) return result(INTERRUPTED);
      VoiceMicLease.assertDictationAvailable();
      failure = 'speech/permission-denied';
      const granted = await requestMicrophone(this.context, current);
      if (!current()) return result(INTERRUPTED);
      if (!granted) {
        await this.discard();
        return result(failure);
      }
      failure = BUSY;
      const mic = new VoiceMicToken('dictation', async (): Promise<void> => {
        await capture.recorder?.cancel();
      }, (): boolean => !current());
      await VoiceMicLease.dictation(mic);
      const release = (): void => VoiceMicLease.release(mic);
      if (!current()) {
        release();
        return result(INTERRUPTED);
      }
      failure = INTERRUPTED;
      const notice = (event: VoiceNotice): void => {
        if (current() && event.type === 'error') this.discard();
      };
      try {
        capture.recorder = new OhosVoiceRecorder(request.seconds, notice, current, release);
      } catch (_) {
        release();
        await this.discard();
        return result(INTERRUPTED);
      }
      await capture.recorder.start();
      if (!current()) return result(INTERRUPTED);
      capture.ready = true;
      return result();
    } catch (_) {
      if (!current()) return result(INTERRUPTED);
      await this.discard();
      return result(failure);
    }
  }

  private async stop(capture: Capture): Promise<RecordState> {
    if (capture.stopping) return result(BUSY);
    if (!capture.ready || !capture.recorder) {
      await this.discard();
      return result(INTERRUPTED);
    }
    capture.stopping = true;
    try {
      const wav = await capture.recorder.finish();
      if (this.capture !== capture) {
        wav?.fill(0);
        return result(INTERRUPTED);
      }
      // SpeechTranscribe requires a canonical header and at least 300 ms of PCM16.
      if (!wav || wav.length < 44 + 9600) {
        wav?.fill(0);
        await this.discard();
        return result(INVALID);
      }
      capture.recorder = undefined;
      capture.wav = wav;
      return result('', wav.length);
    } catch (_) {
      if (this.capture === capture) await this.discard();
      return result(INTERRUPTED);
    }
  }

  private async take(capture: Capture): Promise<RecordState> {
    const wav = capture.wav;
    if (!wav) return result(INTERRUPTED);
    capture.wav = undefined;
    try {
      const encoded = await new util.Base64Helper().encodeToString(wav);
      if (this.capture !== capture) return result(INTERRUPTED);
      return { error: '', length: wav.length, audio: encoded };
    } catch (_) {
      return result(INVALID);
    } finally {
      wav.fill(0);
      if (this.capture === capture) await this.discard();
    }
  }
}
