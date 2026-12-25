import type { Channel } from 'libdsh_ark.so';

export const PAGE_URL: string = 'resource://rawfile/web/index.html';
export const RETIRE_WINDOW: string = 'dsh.window.destroy';
export const PROXY_PERMISSION: string =
  '{"javascriptProxyPermission":{"urlPermissionList":[{"scheme":"resource","host":"rawfile","port":"","path":"web/index.html"}]}}';

type OpenChannel = (listener: (raw: string) => void) => Channel;

interface Reply {
  id: string;
  error: string;
}

function receive(raw: string): string {
  const argument = JSON.stringify(raw).replace(/\u2028/g, '\\u2028').replace(/\u2029/g, '\\u2029');
  return 'window.dshReceive(' + argument + ')';
}

// The proxy whitelist uses path prefixes. Navigation and dispatch both
// require the exact bundled document, including after a renderer reload.
export function allowDocument(url: string, mainFrame: boolean): boolean {
  return mainFrame && url === PAGE_URL;
}

export class DocumentBridge {
  private channel: Channel | null = null;
  private generation: number = 0;
  private trusted: boolean = false;
  private disposed: boolean = false;
  private open: OpenChannel;
  private currentURL: () => string;
  private evaluate: (script: string) => Promise<string>;
  private unavailable: () => void;

  constructor(open: OpenChannel, currentURL: () => string, evaluate: (script: string) => Promise<string>,
    unavailable: () => void) {
    this.open = open;
    this.currentURL = currentURL;
    this.evaluate = evaluate;
    this.unavailable = unavailable;
  }

  begin(url: string): void {
    this.reset();
    this.trusted = !this.disposed && allowDocument(url, true);
  }

  reset(): void {
    this.trusted = false;
    this.generation++;
    const old = this.channel;
    this.channel = null;
    old?.close();
  }

  dispose(): void {
    this.disposed = true;
    this.reset();
  }

  private current(): boolean {
    if (this.trusted && this.currentURL() !== PAGE_URL) this.reset();
    return this.trusted;
  }

  private async deliver(ticket: number, raw: string): Promise<void> {
    // A queued native callback can outlive its original document.
    if (ticket !== this.generation || this.channel === null) return;
    try {
      if (!this.current()) return;
      await this.evaluate(receive(raw));
      return;
    } catch (_) {
      // The host may already have committed the operation. Send only the
      // failure receipt, never the original request or response.
      if (ticket !== this.generation) return;
    }
    try {
      if (!this.current()) return;
      const id = (JSON.parse(raw) as Reply).id;
      if (typeof id === 'string' && id.length > 0) {
        const failure: Reply = { id: id, error: 'ohos/encoding' };
        await this.evaluate(receive(JSON.stringify(failure)));
        return;
      }
    } catch (_) {
      if (ticket !== this.generation) return;
    }
    // A missed event leaves the view out of sync. Retire it before notifying
    // JS so subsequent actions cannot run against a stale subscription.
    this.reset();
    const retired = this.generation;
    try {
      if (this.currentURL() !== PAGE_URL) return;
      await this.evaluate(receive('{"error":"ohos/bridge-unavailable"}'));
    } catch (_) {
      if (retired === this.generation) this.unavailable();
    }
  }

  send(raw: string): boolean {
    try {
      if (typeof raw !== 'string' || !this.current()) return false;
      if (this.channel === null) {
        const ticket = this.generation;
        this.channel = this.open((message: string): void => {
          this.deliver(ticket, message);
        });
      }
      return this.channel.send(raw);
    } catch (_) {
      this.reset();
      return false;
    }
  }
}
