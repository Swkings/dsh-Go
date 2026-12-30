import hilog from '@ohos.hilog';
import notificationManager from '@ohos.notificationManager';
import wantAgent from '@ohos.app.ability.wantAgent';
import type common from '@ohos.app.ability.common';
import type Want from '@ohos.app.ability.Want';
import type { BusinessError } from '@ohos.base';

const ACTION = 'dsh.go.CHAT_ALERT';
const LABEL = 'dsh-go.chat:';
const PROGRESS = LABEL + 'live';
const SLOT = notificationManager.SlotType.SERVICE_INFORMATION;
// NotificationFlagStatus.TYPE_CLOSE is declared on NotificationRequest but
// not exported by the public notificationManager module.
const OFF = 2;

interface AlertRoute {
  key: string;
  proof: string;
}

interface AlertRequest extends AlertRoute {
  option: boolean;
}

interface AlertResult {
  state: string;
  posted?: string;
}

function valid(value: string): boolean {
  return typeof value === 'string' && /^[0-9a-f]{64}$/.test(value);
}

function failure(error: BusinessError): string {
  if (error.code === 801) return 'unsupported';
  if (error.code === 1600004) return 'denied';
  if (error.code === 1600013 || error.code === 1600018) return 'pending';
  return 'failed';
}

// The exported singleton may receive a Want before its ArkWeb document.
// Only Go verifies its proof, through the native channel, never page script.
export class DocumentAlerts {
  private static writes: Promise<void> = Promise.resolve();
  private static owner?: DocumentAlerts;
  private static pending?: AlertRoute;
  private static asked: boolean = false;
  private asking: boolean = false;
  private complete?: (raw: string) => boolean;
  private context: common.UIAbilityContext;

  constructor(context: common.UIAbilityContext) {
    this.context = context;
  }

  static receive(want: Want): boolean {
    if (want.action !== ACTION) return false;
    const key = want.parameters?.['chatAlertKey'];
    const proof = want.parameters?.['chatAlertProof'];
    if (typeof key === 'string' && typeof proof === 'string' && valid(key) && valid(proof)) {
      DocumentAlerts.pending = { key: key, proof: proof };
      DocumentAlerts.owner?.deliver();
    }
    return true;
  }

  static forget(): void {
    DocumentAlerts.pending = undefined;
  }

  attach(complete: (raw: string) => boolean): void {
    this.complete = complete;
    DocumentAlerts.owner = this;
    this.deliver();
  }

  private deliver(): void {
    const tap = DocumentAlerts.pending;
    if (!tap || !this.complete) return;
    if (this.complete(JSON.stringify({ chatAlertClick: tap }))) DocumentAlerts.pending = undefined;
  }

  // One system tray across document reloads. A retiring page must finish
  // cleanup before the replacement can reuse any of its notification ids.
  private static enqueue(work: () => Promise<void>): Promise<void> {
    DocumentAlerts.writes = DocumentAlerts.writes.then(work).catch((): void => {
      hilog.warn(0x3F00, 'DshAlerts', 'Notification cleanup failed');
    });
    return DocumentAlerts.writes;
  }

  close(): void {
    this.complete = undefined;
    if (DocumentAlerts.owner !== this) return;
    DocumentAlerts.owner = undefined;
    // N-API can no longer receive Go's shutdown sweep.
    DocumentAlerts.enqueue(async (): Promise<void> => {
      if (await DocumentAlerts.clear() !== 'ok') {
        hilog.warn(0x3F00, 'DshAlerts', 'Notification cleanup failed');
      }
    });
  }

  private static async withdraw(label: string): Promise<string> {
    try {
      await notificationManager.cancel(0, label);
      return 'ok';
    } catch (error) {
      // A tap or swipe can dismiss the notification after we listed it.
      const reason = error as BusinessError;
      return reason.code === 1600007 ? 'ok' : failure(reason);
    }
  }

  private static async clear(progressOnly: boolean = false): Promise<string> {
    try {
      const active = await notificationManager.getActiveNotifications();
      let state = 'ok';
      for (const item of active) {
        if (item.id !== 0 || !item.label?.startsWith(LABEL)) continue;
        if (item.label !== PROGRESS && (progressOnly || !valid(item.label.slice(LABEL.length)))) continue;
        const result = await DocumentAlerts.withdraw(item.label);
        if (result !== 'ok') state = result;
      }
      return state;
    } catch (error) {
      return failure(error as BusinessError);
    }
  }

  private async permission(request: boolean): Promise<string> {
    try {
      if (!await notificationManager.isNotificationEnabled()) {
        if (this.asking) return 'pending';
        if (!request || DocumentAlerts.owner !== this) return 'denied';
        this.asking = true;
        try {
          // A negative answer ends this gesture. Only another explicit request
          // may open settings when the one-time system prompt is exhausted.
          if (DocumentAlerts.asked) {
            await notificationManager.openNotificationSettingsWithResult(this.context);
          } else {
            DocumentAlerts.asked = true;
            await notificationManager.requestEnableNotification(this.context);
          }
        } finally {
          this.asking = false;
        }
        if (!await notificationManager.isNotificationEnabled()) return 'denied';
      }
      let slot = await notificationManager.getSlot(SLOT);
      if (slot === null) {
        await notificationManager.addSlot(SLOT);
        slot = await notificationManager.getSlot(SLOT);
      }
      if (slot === null || typeof slot.enabled !== 'boolean') return 'failed';
      return slot.enabled && slot.notificationLevel !== notificationManager.SlotLevel.LEVEL_NONE ? 'granted' : 'disabled';
    } catch (error) {
      return failure(error as BusinessError);
    }
  }

  execute(action: string, raw: string, reply: (state: string) => boolean, pending: () => boolean): Promise<void> {
    const work = async (): Promise<void> => {
      const result = await this.apply(action, raw, pending);
      // Go can time out while the OS is publishing. Remove an unclaimed
      // post before a later command can replace it under the same label.
      if (!reply(result.state) && result.posted !== undefined) {
        if (await DocumentAlerts.withdraw(result.posted) !== 'ok') {
          hilog.warn(0x3F00, 'DshAlerts', 'Late notification cleanup failed');
        }
      }
    };
    // A user can leave the permission sheet open indefinitely.
    return action === 'permission' ? work() : DocumentAlerts.enqueue(work);
  }

  private async apply(action: string, raw: string, pending: () => boolean): Promise<AlertResult> {
    try {
      const command = JSON.parse(raw) as AlertRequest;
      if (DocumentAlerts.owner !== this) return { state: 'failed' };
      if (action === 'permission') return { state: await this.permission(command.option === true) };
      if (action === 'clear' || action === 'live.clear') {
        return { state: await DocumentAlerts.clear(action === 'live.clear') };
      }
      if (!valid(command.key)) return { state: 'failed' };
      if (action === 'dismiss') return { state: await DocumentAlerts.withdraw(LABEL + command.key) };
      if (!valid(command.proof) || !pending()) return { state: 'failed' };
      // Progress replaces a single ordinary notification, independent of
      // completed turns or prompts for the same conversation.
      const progress = ['live.running', 'live.approval', 'live.question'].includes(action);
      const label = progress ? PROGRESS : LABEL + command.key;
      let resource = 'chat_alert_' + action;
      if (progress) {
        resource = action === 'live.running' ? 'chat_progress_running' : 'chat_progress_waiting';
      } else if (!['approval', 'question', 'completed', 'stopped', 'failed'].includes(action)) {
        return { state: 'failed' };
      }
      const state = await this.permission(false);
      if (state !== 'granted') return { state: state };
      const info = this.context.abilityInfo;
      const agent = await wantAgent.getWantAgent({
        wants: [{ bundleName: info.bundleName, abilityName: info.name, action: ACTION,
          uri: 'dshgo://chat-alert/' + command.key,
          parameters: { chatAlertKey: command.key, chatAlertProof: command.proof } }],
        requestCode: 0, actionType: wantAgent.OperationType.START_ABILITY, actionFlags: [wantAgent.WantAgentFlags.CONSTANT_FLAG]
      });
      const text = this.context.resourceManager.getStringByNameSync(resource);
      const notice: notificationManager.NotificationRequest = {
        id: 0, label: label, notificationSlotType: SLOT, tapDismissed: true, isAlertOnce: true, wantAgent: agent,
        content: { notificationContentType: notificationManager.ContentType.NOTIFICATION_CONTENT_BASIC_TEXT,
          normal: { title: 'DSH Go', text: text } }
      };
      if (progress || command.option) {
        notice.notificationFlags = { soundEnabled: OFF, vibrationEnabled: OFF, bannerEnabled: OFF };
      }
      if (DocumentAlerts.owner !== this || !pending()) return { state: 'failed' };
      await notificationManager.publish(notice);
      return { state: 'ok', posted: label };
    } catch (error) {
      return { state: failure(error as BusinessError) };
    }
  }
}
