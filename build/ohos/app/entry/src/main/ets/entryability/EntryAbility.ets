import type AbilityConstant from '@ohos.app.ability.AbilityConstant';
import util from '@ohos.util';
import { DocumentAlerts } from '../DocumentAlerts';
import { DocumentShare } from '../DocumentShare';
import { readShare } from '../ShareSource';
import UIAbility from '@ohos.app.ability.UIAbility';
import type Want from '@ohos.app.ability.Want';
import window from '@ohos.window';
import { engine } from '../Engine';
import { DocumentBridge, RETIRE_WINDOW } from '../DocumentBridge';
import { DocumentRecord } from '../DocumentRecord';
import { DocumentVoice } from '../DocumentVoice';

export default class EntryAbility extends UIAbility {
  onCreate(want: Want, launch: AbilityConstant.LaunchParam): void {
    this.route(want, launch);
  }

  onNewWant(want: Want, launch: AbilityConstant.LaunchParam): void {
    this.route(want, launch);
  }

  private route(want: Want, launch: AbilityConstant.LaunchParam): void {
    if (DocumentAlerts.receive(want)) return;
    if (!DocumentShare.receive(want, launch, readShare, (): string => util.generateRandomUUID())) {
      DocumentBridge.route(want.uri);
    }
  }

  onWindowStageCreate(stage: window.WindowStage): void {
    stage.loadContent('pages/Index').catch((): void => {
      this.context.terminateSelf().catch((): void => {});
    });
  }

  onWindowStageDestroy(): void {
    DocumentShare.foreground(false);
    this.context.eventHub.emit(RETIRE_WINDOW);
  }

  onForeground(): void {
    DocumentShare.foreground(true);
    DocumentRecord.foreground(this.context);
    DocumentVoice.foreground(this);
    engine?.onForeground(this);
  }

  onBackground(): void {
    DocumentShare.foreground(false);
    DocumentRecord.background(this.context);
    DocumentVoice.background(this);
    engine?.onBackground(this);
  }

  onDestroy(): void {
    DocumentShare.foreground(false);
    DocumentAlerts.forget();
    DocumentBridge.forgetRoute();
    DocumentRecord.background(this.context);
    DocumentVoice.destroy(this);
    engine?.onDestroy(this);
    this.context.eventHub.emit(RETIRE_WINDOW);
  }
}
