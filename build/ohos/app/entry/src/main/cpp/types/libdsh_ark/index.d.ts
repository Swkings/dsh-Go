export interface Channel {
  send(raw: string): boolean;
  close(): void;
}

interface Binding {
  open(handler: (raw: string) => void): Channel;
}

declare const dsh: Binding;
export default dsh;
