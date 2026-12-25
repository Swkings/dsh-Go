// DSH web may only export terminal/attach. Keep its duplex stream local to
// the authenticated connection that opened terminal/follow.
export function missingFollow(endpoint, frame) {
  return endpoint === 'terminal/follow' && frame.type === 'error'
    && frame.error?.code === 'gateway/invocation-unavailable'
    && frame.error.details?.endpoint === endpoint;
}

const failure = (code, message, details = {}) => ({ ok: false, error: { code, message, details } });
const closed = () => failure('terminal/unavailable', 'The attachment closed; input will not be replayed.');
const refused = reason => failure('terminal/control-unavailable', 'Terminal input is unavailable.', { reason });

export function attachment(streams, args) {
  for (const entry of streams.values()) {
    if (entry.terminal?.matches(args)) return entry.terminal;
  }
}

export class TerminalFollow {
  #target;
  #send;
  #pending;
  #sequence = 0;
  #writable = false;

  constructor(args, send) {
    this.#target = args;
    this.#send = send;
  }

  matches({ agentId, id, attachmentId }) {
    const target = this.#target;
    return target.agentId === agentId && target.id === id && target.attachmentId === attachmentId;
  }

  frame(value) {
    if (value.type === 'ack') {
      if (!this.#pending || value.sequence !== this.#sequence) throw new Error('Unexpected terminal acknowledgement.');
      const pending = this.#pending;
      this.#pending = undefined;
      if (value.refusal) this.#writable = false;
      pending.resolve(value.refusal ? refused(value.refusal) : { ok: true, value: null });
      return;
    }
    if (value.type !== 'snapshot' && value.type !== 'state') return value;
    this.#writable = value.writable === true && value.info.state === 'running';
    const controllerId = this.#writable ? this.#target.attachmentId : undefined;
    return { ...value, info: { ...value.info, controllerId } };
  }

  // Both clients serialize unary calls. An outstanding command must finish
  // before advancing the physical attachment's independent sequence.
  input(endpoint, args) {
    if (!this.#send) return closed();
    if (!this.#writable) return refused('read-only');
    if (this.#pending) return failure('bad-request', 'Terminal input is still pending.');
    const command = endpoint === 'terminal/write'
      ? { type: 'write', data: args.data }
      : { type: 'resize', cols: args.cols, rows: args.rows };
    const pending = this.#pending = Promise.withResolvers();
    try { this.#send({ ...command, sequence: ++this.#sequence }); }
    catch { this.close(); }
    return pending.promise;
  }

  close() {
    this.#send = undefined;
    this.#pending?.resolve(closed());
    this.#pending = undefined;
  }
}
