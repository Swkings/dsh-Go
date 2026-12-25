import UIAbility from '@ohos.app.ability.UIAbility';
import window from '@ohos.window';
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

  onDestroy(): void {
    this.context.eventHub.emit(RETIRE_WINDOW);
  }
}
