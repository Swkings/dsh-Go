import type Want from '@ohos.app.ability.Want';
import type AbilityConstant from '@ohos.app.ability.AbilityConstant';

export interface TextRecord {
  utd: string;
  content?: string;
  title?: string;
  uri?: string;
}

export type ReadShare = (want: Want) => Promise<TextRecord[]>;

interface Offer {
  id: string;
  read?: () => Promise<TextRecord[]>;
}

export interface ShareState {
  id: string;
  error?: string;
  text?: string;
  title?: string;
}

function preview(id: string, records: TextRecord[]): ShareState {
  let text = '';
  let title = '';
  for (const record of records) {
    if (record.uri || !['general.text', 'general.plain-text', 'general.hyperlink'].includes(record.utd) ||
      typeof record.content !== 'string') return { id: id, error: 'share/read' };
    if (!title && typeof record.title === 'string') {
      title = record.title.slice(0, 4096).replace(/[\uD800-\uDBFF]$/, '').trim();
    }
    const part = record.content.trim();
    if (!part) continue;
    if (text.length + (text ? 2 : 0) + part.length > 200000) return { id: id, error: 'share/too-large' };
    text += (text ? '\n\n' : '') + part;
  }
  return { id: id, text: text, title: title };
}

// Keep the Want solely in the singleton ability until the user asks to
// preview it. No Want fields or provider errors are forwarded to the page.
export class DocumentShare {
  private static owner?: DocumentShare;
  private static offer?: Offer;
  private static visible: boolean = false;
  private notify: (raw: string) => void;

  constructor(notify: (raw: string) => void) {
    if (DocumentShare.owner) DocumentShare.offer = undefined;
    DocumentShare.owner = this;
    this.notify = notify;
  }

  static receive(want: Want, launch: AbilityConstant.LaunchParam, read: ReadShare | null, uuid: () => string): boolean {
    if (launch.launchReasonMessage !== 'ReasonMessage_SystemShare') return false;
    if (read !== null) {
      DocumentShare.offer = { id: 'text:' + uuid(), read: (): Promise<TextRecord[]> => read(want) };
      if (DocumentShare.visible) DocumentShare.changed();
    }
    return true;
  }

  private static changed(): void {
    DocumentShare.owner?.notify('{"event":"mobile:replay"}');
  }

  static foreground(visible: boolean): void {
    DocumentShare.visible = visible;
    if (!DocumentShare.offer) return;
    if (!visible) DocumentShare.offer = undefined;
    DocumentShare.changed();
  }

  close(): void {
    if (DocumentShare.owner !== this) return;
    DocumentShare.owner = undefined;
    DocumentShare.offer = undefined;
  }

  async execute(action: string, id?: string): Promise<ShareState> {
    const offer = DocumentShare.owner === this && DocumentShare.visible ? DocumentShare.offer : undefined;
    if (action === 'share.pending') return { id: offer?.read ? offer.id : '' };
    if (!offer || offer.id !== id) return { id: '', error: 'share/stale' };
    if (action === 'share.cancel') {
      DocumentShare.offer = undefined;
      return { id: offer.id };
    }
    const read = offer.read;
    if (!read || action !== 'share.preview') return { id: '', error: 'share/stale' };
    // A replacement, a background transition, or a new document retires
    // in-flight reads. Keep only the ticket while the user reviews the text.
    offer.read = undefined;
    try {
      const records = await read();
      if (offer === DocumentShare.offer) return preview(offer.id, records);
    } catch (_) {
      if (offer === DocumentShare.offer) return { id: offer.id, error: 'share/read' };
    }
    return { id: '', error: 'share/stale' };
  }
}
