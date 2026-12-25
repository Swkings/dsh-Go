import UIAbility from '@ohos.app.ability.UIAbility';
import window from '@ohos.window';
import { engine } from '../Engine';
import { RETIRE_WINDOW } from '../DocumentBridge';

export default class EntryAbility extends UIAbility {
  onWindowStageCreate(stage: window.WindowStage): void {
    stage.loadContent('pages/Index').catch((): void => {
      this.context.terminateSelf().catch((): void => {});
    });
  }

  onWindowStageDestroy(): void {
    this.context.eventHub.emit(RETIRE_WINDOW);
  }

  onForeground(): void {
    engine?.onForeground(this);
  }

  onBackground(): void {
    engine?.onBackground(this);
  }

  onDestroy(): void {
    engine?.onDestroy(this);
    this.context.eventHub.emit(RETIRE_WINDOW);
  }
}
