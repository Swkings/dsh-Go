import type common from '@ohos.app.ability.common';
import type UIAbility from '@ohos.app.ability.UIAbility';
import type { Channel } from 'libdsh_ark.so';

export interface EngineOwner {
  open(context: common.UIAbilityContext, listener: (raw: string) => void): Channel;
  voiceCall(ability: UIAbility, active: boolean): void;
  onForeground(ability: UIAbility): void;
  onBackground(ability: UIAbility): void;
  onDestroy(ability: UIAbility): void;
}
