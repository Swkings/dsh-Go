import { strict as assert } from 'node:assert';
import { test } from 'node:test';
import { attachment, missingFollow, TerminalFollow } from '../agent-host/lib/remote/terminal.js';

const target = { agentId: 'session', id: 'terminal', attachmentId: 'attachment' };
const running = { type: 'snapshot', info: { state: 'running' }, writable: true };

test('only an unavailable native terminal/follow allows adaptation', () => {
  const error = { code: 'gateway/invocation-unavailable', details: { endpoint: 'terminal/follow' } };
  const frame = { type: 'error', error };
  assert.equal(missingFollow('terminal/follow', frame), true);
  assert.equal(missingFollow('terminal/retain', frame), false);
  assert.equal(missingFollow('terminal/follow', { type: 'item' }), false);
  for (const failure of [{ ...error, code: 'PERMISSION_DENIED' }, { ...error, details: { endpoint: 'other' } }]) {
    assert.equal(missingFollow('terminal/follow', { type: 'error', error: failure }), false);
  }
});

test('input is scoped to one authenticated connection, owner, terminal and attachment', () => {
  const terminal = new TerminalFollow(target, () => assert.fail('unexpected input'));
  const streams = new Map([['stream', { terminal }]]);
  assert.equal(attachment(streams, target), terminal);
  assert.equal(attachment(new Map(), target), undefined);
  for (const k of Object.keys(target)) assert.equal(attachment(streams, { ...target, [k]: 'other' }), undefined);
  const snapshot = terminal.frame(running);
  assert.equal(snapshot.info.controllerId, target.attachmentId);
  const state = terminal.frame({ type: 'state', writable: false, info: snapshot.info });
  assert.equal(state.info.controllerId, undefined);
  assert.equal(terminal.input('terminal/write', { data: 'ignored' }).error.details.reason, 'read-only');
});

test('the DSH acknowledgment alone settles a write; a refusal revokes input', async () => {
  const sent = [];
  const terminal = new TerminalFollow(target, command => sent.push(command));
  terminal.frame(running);
  let settled = false;
  const write = terminal.input('terminal/write', { sequence: 42, data: 'text' }).then(result => {
    settled = true;
    return result;
  });
  await Promise.resolve();
  assert.equal(settled, false);
  assert.equal(terminal.input('terminal/resize', { cols: 80, rows: 24 }).ok, false);
  assert.equal(terminal.frame({ type: 'ack', sequence: 1 }), undefined);
  assert.equal((await write).ok, true);
  const resize = terminal.input('terminal/resize', { sequence: 1, cols: 88, rows: 26 });
  terminal.frame({ type: 'ack', sequence: 2, refusal: 'read-only' });
  assert.equal((await resize).error.code, 'terminal/control-unavailable');
  assert.equal(terminal.input('terminal/write', { data: 'ignored' }).ok, false);
  assert.deepEqual(sent, [
    { type: 'write', data: 'text', sequence: 1 },
    { type: 'resize', cols: 88, rows: 26, sequence: 2 },
  ]);
});

test('lost attachment releases pending input without replay or synthetic success', async () => {
  let calls = 0;
  const terminal = new TerminalFollow(target, () => calls++);
  terminal.frame(running);
  const input = terminal.input('terminal/write', { data: 'once' });
  assert.throws(() => terminal.frame({ type: 'ack', sequence: 5 }));
  terminal.close();
  terminal.close();
  assert.equal((await input).error.code, 'terminal/unavailable');
  assert.equal(terminal.input('terminal/write', { data: 'ignored' }).ok, false);
  assert.equal(calls, 1);
});
