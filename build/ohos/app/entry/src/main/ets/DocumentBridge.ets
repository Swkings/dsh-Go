import type { Channel } from 'libdsh_ark.so';

export const PAGE_URL: string = 'resource://rawfile/web/index.html';
export const RETIRE_WINDOW: string = 'dsh.window.destroy';
const OPEN_ROOM: string = 'window.dshCompanionPending = true; window.dispatchEvent(new Event("dsh:open-companion"))';
export const PROXY_PERMISSION: string =
  '{"javascriptProxyPermission":{"urlPermissionList":[{"scheme":"resource","host":"rawfile","port":"","path":"web/index.html"}]}}';

type OpenChannel = (listener: (raw: string) => void) => Channel;

interface VoiceEvent {
  event: string;
  data: string;
}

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
  // The singleton ability may receive the card action before ArkWeb has a page.
  private static roomPending: boolean = false;
  private static ready?: DocumentBridge;
  private channel: Channel | null = null;
  private generation: number = 0;
  private trusted: boolean = false;
  private disposed: boolean = false;
  private open: OpenChannel;
  private openVoice?: OpenChannel;
  private voice?: Channel;
  private currentURL: () => string;
  private evaluate: (script: string) => Promise<string>;
  private unavailable: () => void;

  static route(uri?: string): void {
    if (uri !== 'dshgo://open/companion') return;
    DocumentBridge.roomPending = true;
    DocumentBridge.ready?.openRoom();
  }

  static forgetRoute(): void {
    DocumentBridge.roomPending = false;
  }

  loaded(url: string): void {
    if (url !== PAGE_URL || !this.current()) return;
    DocumentBridge.ready = this;
    this.openRoom();
  }

  private openRoom(): void {
    if (!DocumentBridge.roomPending || !this.current()) return;
    DocumentBridge.roomPending = false;
    const ticket = this.generation;
    this.evaluate(OPEN_ROOM).catch((): void => {
      if (ticket === this.generation) this.unavailable();
    });
  }

  constructor(open: OpenChannel, currentURL: () => string, evaluate: (script: string) => Promise<string>,
    unavailable: () => void, openVoice?: OpenChannel) {
    this.open = open;
    this.openVoice = openVoice;
    this.currentURL = currentURL;
    this.evaluate = evaluate;
    this.unavailable = unavailable;
  }

  begin(url: string): void {
    this.reset();
    this.trusted = !this.disposed && allowDocument(url, true);
  }

  reset(): void {
    if (DocumentBridge.ready === this) DocumentBridge.ready = undefined;
    this.trusted = false;
    this.generation++;
    this.voice?.close();
    this.voice = undefined;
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
      if (raw.startsWith('voice:')) {
        if (!this.openVoice) return false;
        if (!this.voice) {
          const ticket = this.generation;
          this.voice = this.openVoice((data: string): void => {
            const event: VoiceEvent = { event: 'voice:call', data: data };
            this.deliver(ticket, JSON.stringify(event));
          });
        }
        return this.voice.send(raw.substring(6));
      }
      return this.channel.send(raw);
    } catch (_) {
      this.reset();
      return false;
    }
  }
}
