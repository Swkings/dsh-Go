import UIAbility from '@ohos.app.ability.UIAbility';
import type Want from '@ohos.app.ability.Want';
import window from '@ohos.window';
import { engine } from '../Engine';
import { DocumentBridge, RETIRE_WINDOW } from '../DocumentBridge';
import { DocumentRecord } from '../DocumentRecord';

export default class EntryAbility extends UIAbility {
  onCreate(want: Want): void {
    DocumentBridge.route(want.uri);
  }

  onNewWant(want: Want): void {
    DocumentBridge.route(want.uri);
  }

  onWindowStageCreate(stage: window.WindowStage): void {
    stage.loadContent('pages/Index').catch((): void => {
      this.context.terminateSelf().catch((): void => {});
    });
  }

  onWindowStageDestroy(): void {
    this.context.eventHub.emit(RETIRE_WINDOW);
  }

  onForeground(): void {
    DocumentRecord.foreground(this.context);
    engine?.onForeground(this);
  }

  onBackground(): void {
    DocumentRecord.background(this.context);
    engine?.onBackground(this);
  }

  onDestroy(): void {
    DocumentBridge.forgetRoute();
    DocumentRecord.background(this.context);
    engine?.onDestroy(this);
    this.context.eventHub.emit(RETIRE_WINDOW);
  }
}
