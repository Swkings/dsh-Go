import type { EngineChannel } from 'libdsh_ark.so';
import type { SecretVault } from './SecretVault';

// This key belongs to the Go draft format. A command never chooses a record
// or supplies a filename, including on the engine-enabled build.
const DRAFT_KEY: string = 'wails.chat-drafts-v1';

interface DraftCommand {
  id: string;
  action: string;
  value?: string;
}

interface DraftState {
  ok: boolean;
  error: string;
  value: string | null;
}

interface DraftReceipt {
  id: string;
  state: DraftState;
}

type Receive = (raw: string) => void;
type OpenNative = (receive: Receive, hasEngine: boolean) => EngineChannel;

// Only Go can send commands to this private callback. The page only gets
// DocumentBridge.send and cannot complete requests or select vault actions.
export class DraftChannel implements EngineChannel {
  private vault: SecretVault;
  private channel: EngineChannel | null = null;

  constructor(vault: SecretVault, open: OpenNative, engine: Receive | null) {
    this.vault = vault;
    this.channel = open((raw: string): void => {
      if (this.channel === null) return;
      const command = JSON.parse(raw) as DraftCommand;
      if (command.action.startsWith('draft.')) {
        this.execute(command);
      } else if (engine !== null) {
        engine(raw);
      }
    }, engine !== null);
  }

  send(raw: string): boolean {
    return this.channel?.send(raw) === true;
  }

  complete(raw: string): boolean {
    return this.channel?.complete(raw) === true;
  }

  close(): void {
    const old = this.channel;
    this.channel = null;
    old?.close();
  }

  private async execute(command: DraftCommand): Promise<void> {
    const state: DraftState = { ok: false, error: 'vault/invalid', value: null };
    const current = (): void => {
      if (this.channel === null) throw new Error('cancelled');
    };
    try {
      if (command.action === 'draft.read') {
        state.value = await this.vault.read(DRAFT_KEY, current);
        state.ok = true;
      } else if (command.action === 'draft.write' && typeof command.value === 'string') {
        await this.vault.write(DRAFT_KEY, command.value, current);
        state.ok = true;
      } else if (command.action === 'draft.delete') {
        await this.vault.delete(DRAFT_KEY, current);
        state.ok = true;
      }
      if (state.ok) state.error = '';
    } catch (_) {
      state.error = 'vault/unavailable';
    }
    if (this.channel === null) return;
    const reply: DraftReceipt = { id: command.id, state: state };
    this.complete(JSON.stringify(reply));
  }
}
