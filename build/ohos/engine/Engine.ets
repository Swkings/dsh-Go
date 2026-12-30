import type common from '@ohos.app.ability.common';
import type UIAbility from '@ohos.app.ability.UIAbility';
import dsh from 'libdsh_ark.so';
import type { Channel, EngineChannel } from 'libdsh_ark.so';
import type { EngineOwner } from './EngineOwner';
import { EngineDriver } from './EngineDriver';
import { DocumentAlerts } from './DocumentAlerts';
import { DocumentShare } from './DocumentShare';
import { DraftChannel } from './DraftChannel';
import { DocumentExport } from './DocumentExport';
import { DocumentRecord } from './DocumentRecord';
import { DocumentWidget } from './DocumentWidget';
import { SecretVault } from './SecretVault';
import { RuntimeController } from './runtime/RuntimeController';

class LocalEngine implements EngineOwner {
  open(context: common.UIAbilityContext, listener: (raw: string) => void): Channel {
    const app = context.getApplicationContext();
    return new EngineDriver(RuntimeController.get(app),
      (receive: (raw: string) => void): EngineChannel =>
        new DraftChannel(new SecretVault(app.filesDir),
          (native: (raw: string) => void, hasEngine: boolean): EngineChannel =>
            dsh.open(listener, native, hasEngine), receive, new DocumentExport(context), new DocumentRecord(context),
          new DocumentWidget(app), new DocumentShare(listener), new DocumentAlerts(context)));
  }

  voiceCall(ability: UIAbility, active: boolean): void {
    RuntimeController.setVoiceCallBackground(ability, active);
  }

  onForeground(ability: UIAbility): void {
    RuntimeController.onForeground(ability);
  }

  onBackground(ability: UIAbility): void {
    RuntimeController.onBackground(ability);
  }

  onDestroy(ability: UIAbility): void {
    RuntimeController.onDestroy(ability);
  }
}

export const engine: EngineOwner | null = new LocalEngine();
