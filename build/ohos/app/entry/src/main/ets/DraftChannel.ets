import type { EngineChannel } from 'libdsh_ark.so';
import type { DocumentExport, ImportState } from './DocumentExport';
import type { DocumentRecord, RecordState } from './DocumentRecord';
import type { DocumentShare, ShareState } from './DocumentShare';
import type { DocumentAlerts } from './DocumentAlerts';
import type { DocumentWidget } from './DocumentWidget';
import type { SecretVault } from './SecretVault';

// Go records have their own formats. Neither a filename nor an arbitrary
// HUKS record name can be supplied on the wire.
function fixedRecord(name: string): string {
  switch (name) {
    case 'draft': return 'wails.chat-drafts-v1';
    case 'light': return 'wails.companion-light-v1';
    case 'notes': return 'wails.companion-notes-v1';
    case 'pair': return 'wails.computers-v1';
    case 'alertKey': return 'wails.chat-alert-signing-v1';
    case 'ssh': return 'wails.ssh-profiles-v1';
    case 'cloud': return 'wails.remote-account-v1';
    case 'compact': return 'wails.chat-compactions-v1';
    case 'backup': return 'wails.remote.session_backup.v1.key';
    default: return '';
  }
}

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
  state: DraftState | RecordState | ImportState | ShareState | string;
}

type Receive = (raw: string) => void;
type OpenNative = (receive: Receive, hasEngine: boolean) => EngineChannel;

// Only Go can send commands to this private callback. The page only gets
// DocumentBridge.send and cannot complete requests or select vault actions.
export class DraftChannel implements EngineChannel {
  private vault: SecretVault;
  private channel: EngineChannel | null = null;
  private recorder?: DocumentRecord;
  private shares?: DocumentShare;
  private alerts?: DocumentAlerts;

  constructor(vault: SecretVault, open: OpenNative, engine: Receive | null, documents?: DocumentExport,
    recorder?: DocumentRecord, widget?: DocumentWidget, shares?: DocumentShare, alerts?: DocumentAlerts) {
    this.vault = vault;
    this.recorder = recorder;
    this.shares = shares;
    this.channel = open((raw: string): void => {
      if (this.channel === null) return;
      const command = JSON.parse(raw) as DraftCommand;
      const dot = command.action.indexOf('.');
      if (command.action === 'export.cache' || command.action === 'export.save') {
        this.exportFile(command, documents);
      } else if (command.action === 'import.base' || command.action === 'import.pick') {
        this.importFile(command, documents);
      } else if (command.action.startsWith('record.')) {
        this.record(command);
      } else if (command.action === 'widget.update') {
        this.updateWidget(command, widget);
      } else if (command.action.startsWith('share.')) {
        this.share(command);
      } else if (command.action.startsWith('alert.')) {
        this.alert(command);
      } else if (dot >= 0) {
        this.execute(command, fixedRecord(command.action.substring(0, dot)), command.action.substring(dot + 1));
      } else if (engine !== null) {
        engine(raw);
      }
    }, engine !== null);
    this.alerts = alerts;
    alerts?.attach((raw: string): boolean => this.complete(raw));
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
    this.alerts?.close();
    this.alerts = undefined;
    this.shares?.close();
    this.shares = undefined;
    this.recorder?.close();
    this.recorder = undefined;
    old?.close();
  }

  private alert(command: DraftCommand): void {
    const reply = (state: string): boolean => {
      const receipt: DraftReceipt = { id: command.id, state: state };
      return this.complete(JSON.stringify(receipt));
    };
    if (this.alerts && typeof command.value === 'string') {
      this.alerts.execute(command.action.slice('alert.'.length), command.value, reply,
        (): boolean => this.complete(JSON.stringify({ chatAlertPending: command.id })));
    } else {
      reply('unsupported');
    }
  }

  private async share(command: DraftCommand): Promise<void> {
    let state: ShareState = { id: '' };
    if (this.shares) state = await this.shares.execute(command.action, command.value);
    if (this.channel === null) return;
    const reply: DraftReceipt = { id: command.id, state: state };
    this.complete(JSON.stringify(reply));
  }

  private async record(command: DraftCommand): Promise<void> {
    let state: RecordState = { error: 'speech/interrupted', length: 0 };
    if (this.recorder && typeof command.value === 'string') {
      state = await this.recorder.execute(command.action, command.value);
    }
    if (this.channel === null) return;
    const reply: DraftReceipt = { id: command.id, state: state };
    this.complete(JSON.stringify(reply));
  }

  private async updateWidget(command: DraftCommand, widget?: DocumentWidget): Promise<void> {
    let saved = false;
    try {
      if (widget && typeof command.value === 'string') saved = await widget.update(command.value);
    } catch (_) {
      // A provider failure may happen after the store has committed the snapshot.
      saved = false;
    }
    if (this.channel === null) return;
    const reply: DraftReceipt = { id: command.id, state: saved ? 'saved' : 'companion/widget-failed' };
    this.complete(JSON.stringify(reply));
  }

  private async importFile(command: DraftCommand, documents?: DocumentExport): Promise<void> {
    let state: ImportState | string = { name: '', error: 'share/dialog' };
    if (command.action === 'import.base') {
      state = documents?.filesDir ?? '';
    } else if (documents && typeof command.value === 'string') {
      state = await documents.select(command.value, (): boolean => this.channel !== null);
    }
    if (this.channel === null) return;
    const reply: DraftReceipt = { id: command.id, state: state };
    this.complete(JSON.stringify(reply));
  }

  private async exportFile(command: DraftCommand, documents?: DocumentExport): Promise<void> {
    let state = 'share/dialog';
    if (documents !== undefined) {
      if (command.action === 'export.cache') {
        state = documents.cacheDir;
      } else if (typeof command.value === 'string') {
        state = await documents.save(command.value, (): boolean => this.channel !== null);
      }
    }
    if (this.channel === null) return;
    const reply: DraftReceipt = { id: command.id, state: state };
    this.complete(JSON.stringify(reply));
  }

  private async execute(command: DraftCommand, key: string, action: string): Promise<void> {
    const state: DraftState = { ok: false, error: 'vault/invalid', value: null };
    const current = (): void => {
      if (this.channel === null) throw new Error('cancelled');
    };
    try {
      if (key !== '' && action === 'read') {
        state.value = await this.vault.read(key, current);
        state.ok = true;
      } else if (key !== '' && action === 'write' && typeof command.value === 'string') {
        await this.vault.write(key, command.value, current);
        state.ok = true;
      } else if (key !== '' && action === 'delete') {
        await this.vault.delete(key, current);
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
