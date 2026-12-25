import type common from '@ohos.app.ability.common';
import type UIAbility from '@ohos.app.ability.UIAbility';
import dsh from 'libdsh_ark.so';
import type { Channel, EngineChannel } from 'libdsh_ark.so';
import type { EngineOwner } from './EngineOwner';
import { EngineDriver } from './EngineDriver';
import { RuntimeController } from './runtime/RuntimeController';

class LocalEngine implements EngineOwner {
  open(context: common.UIAbilityContext, listener: (raw: string) => void): Channel {
    return new EngineDriver(RuntimeController.get(context.getApplicationContext()),
      (receive: (raw: string) => void): EngineChannel => dsh.open(listener, receive));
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
