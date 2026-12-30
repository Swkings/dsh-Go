import notificationManager from '@ohos.notificationManager';
import wantAgent from '@ohos.app.ability.wantAgent';
import type common from '@ohos.app.ability.common';
import type Want from '@ohos.app.ability.Want';
import type { BusinessError } from '@ohos.base';

const ACTION = 'dsh.go.CHAT_ALERT';
const LABEL = 'dsh-go.chat:';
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
  private static owner?: DocumentAlerts;
  private static pending?: AlertRoute;
  private static asking: boolean = false;
  private static asked: boolean = false;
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
    DocumentAlerts.pending = undefined;
    this.complete(JSON.stringify({ chatAlertClick: tap }));
  }

  close(): void {
    if (DocumentAlerts.owner === this) DocumentAlerts.owner = undefined;
    this.complete = undefined;
  }

  private async permission(request: boolean): Promise<string> {
    try {
      if (!await notificationManager.isNotificationEnabled()) {
        if (DocumentAlerts.asking) return 'pending';
        if (!request || DocumentAlerts.owner !== this) return 'denied';
        DocumentAlerts.asking = true;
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
          DocumentAlerts.asking = false;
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

  async execute(action: string, raw: string): Promise<string> {
    try {
      const command = JSON.parse(raw) as AlertRequest;
      if (DocumentAlerts.owner !== this) return 'failed';
      if (action === 'permission') return await this.permission(command.option === true);
      if (action === 'clear') {
        const active = await notificationManager.getActiveNotifications();
        for (const item of active) {
          if (DocumentAlerts.owner !== this) return 'failed';
          if (item.id === 0 && item.label?.startsWith(LABEL)) await notificationManager.cancel(0, item.label);
        }
        return 'ok';
      }
      if (!valid(command.key)) return 'failed';
      const label = LABEL + command.key;
      if (action === 'dismiss') {
        await notificationManager.cancel(0, label);
        return 'ok';
      }
      if (!['approval', 'question', 'completed', 'stopped', 'failed'].includes(action) || !valid(command.proof)) return 'failed';
      const state = await this.permission(false);
      if (state !== 'granted') return state;
      const info = this.context.abilityInfo;
      const agent = await wantAgent.getWantAgent({
        wants: [{ bundleName: info.bundleName, abilityName: info.name, action: ACTION,
          uri: 'dshgo://chat-alert/' + command.key,
          parameters: { chatAlertKey: command.key, chatAlertProof: command.proof } }],
        requestCode: 0, actionType: wantAgent.OperationType.START_ABILITY, actionFlags: [wantAgent.WantAgentFlags.CONSTANT_FLAG]
      });
      const text = this.context.resourceManager.getStringByNameSync('chat_alert_' + action);
      const notice: notificationManager.NotificationRequest = {
        id: 0, label: label, notificationSlotType: SLOT, tapDismissed: true, isAlertOnce: true, wantAgent: agent,
        content: { notificationContentType: notificationManager.ContentType.NOTIFICATION_CONTENT_BASIC_TEXT,
          normal: { title: 'DSH Go', text: text } }
      };
      if (command.option) {
        notice.notificationFlags = { soundEnabled: OFF, vibrationEnabled: OFF, bannerEnabled: OFF };
      }
      if (DocumentAlerts.owner !== this) return 'failed';
      await notificationManager.publish(notice);
      return 'ok';
    } catch (error) {
      return failure(error as BusinessError);
    }
  }
}
