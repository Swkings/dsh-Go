export interface Channel {
  send(raw: string): boolean;
  close(): void;
}

export interface EngineChannel extends Channel {
  complete(raw: string): boolean;
}

interface Binding {
  open(handler: (raw: string) => void, native: (raw: string) => void, hasEngine?: boolean): EngineChannel;
  open(handler: (raw: string) => void): Channel;
}

declare const dsh: Binding;
export default dsh;
