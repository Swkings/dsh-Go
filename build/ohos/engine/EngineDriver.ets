import type { Channel, EngineChannel } from 'libdsh_ark.so';
import type { RuntimeController } from './runtime/RuntimeController';
import { RuntimeChannelError } from './runtime/RuntimeCore';

interface Command {
  id: string;
  action: string;
}

class EngineState {
  phase: string = 'idle';
  method: string = 'ohos-embedded';
  current: boolean = false;
  node: string = '';
  dsh: string = '';
  error: string = '';
  port?: number;
  token?: string;
}

interface Receipt {
  id: string;
  state: EngineState;
}

type OpenNative = (receive: (raw: string) => void) => EngineChannel;

// The application owns Node. A page owns only the channel used to talk to it.
export class EngineDriver implements Channel {
  private controller: RuntimeController;
  private channel: EngineChannel | null;

  constructor(controller: RuntimeController, open: OpenNative) {
    this.controller = controller;
    this.channel = open((raw: string): void => {
      if (this.channel !== null) this.execute(JSON.parse(raw) as Command);
    });
  }

  send(raw: string): boolean {
    return this.channel?.send(raw) === true;
  }

  close(): void {
    this.channel?.close();
    this.channel = null;
  }

  private async execute(command: Command): Promise<void> {
    const action = command.action;
    const state = new EngineState();
    let failure = '';
    try {
      if (action === 'install') await this.controller.install(false);
      else if (action === 'start') await this.controller.start(null, false, null, false);
      else if (action === 'stop') await this.controller.stop();
      else await this.controller.initialize();
    } catch (error) {
      if (error instanceof RuntimeChannelError && error.code === 'ohos_restart_required') failure = 'mobile/ohos-restart';
      else if (action === 'install') failure = 'mobile/install';
      else if (action === 'stop') failure = 'mobile/ohos-stop';
      else failure = 'mobile/ohos-runtime';
    }
    if (this.channel === null) return;
    try {
      this.controller.collect();
      const snapshot = this.controller.snapshot();
      const phase = snapshot.get('phase') as string;
      state.current = this.controller.current();
      state.node = (snapshot.get('nodeVersion') as string | null) ?? '';
      state.dsh = (snapshot.get('dshVersion') as string | null) ?? '';
      if (phase === 'running') state.phase = 'ready';
      else if (phase === 'starting' || phase === 'installing' || phase === 'stopping') state.phase = phase;
      else if (snapshot.get('launchSpawned') === true || snapshot.get('resetPending') === true ||
        failure === 'mobile/ohos-restart') state.phase = 'restart';
      else if (phase === 'error' && failure === '') failure = 'mobile/ohos-runtime';
      // Never serialize host snapshots. They can include logs and launch credentials.
      if (action === 'credentials' && state.phase === 'ready' && failure === '') {
        const match = /^http:\/\/127\.0\.0\.1:(\d+)\/?$/.exec(snapshot.get('baseUrl') as string);
        if (match !== null) {
          state.port = Number(match[1]);
          state.token = snapshot.get('token') as string;
        }
      }
    } catch (_) {
      state.phase = 'missing';
      failure = 'mobile/ohos-runtime';
    }
    state.error = failure;
    const reply: Receipt = { id: command.id, state: state };
    this.channel.complete(JSON.stringify(reply));
  }
}
