// Files the App hands a live session land under its folder's .dsh-go/uploads,
// in one piece or in chunks, and nowhere else.
import assert from 'node:assert/strict';
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, symlinkSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { AgentHub as HostHub } from '../agent-host/lib/agents/hub.js';
import { createAgentCommands as hostCommands, runAgentCommand as hostRun } from '../agent-host/lib/agents/commands.js';
import { AgentHub as BridgeHub } from '../bridge/dsh-go-bridge/lib/agents/hub.js';
import { createAgentCommands as bridgeCommands, runAgentCommand as bridgeRun } from '../bridge/dsh-go-bridge/lib/agents/commands.js';

const b64 = text => Buffer.from(text).toString('base64');
const ok = reply => { assert.equal(reply.ok, true, JSON.stringify(reply.error)); return reply.result; };
const fails = (reply, code) => { assert.equal(reply.ok, false); assert.equal(reply.error.code, code); };

async function fixture(t, Hub, commands, run) {
  const root = mkdtempSync(join(tmpdir(), 'agent-upload-')), cwd = join(root, 'project');
  mkdirSync(cwd);
  const backend = { id: 'codex', descriptor: { label: 'Fixture' }, async open(target) {
    return { ref: { backendId: 'codex', sessionId: target.sessionId }, cwd, status: 'idle', capabilities: {},
      history: async () => [], subscribe: () => () => {}, async dispose() {} };
  } };
  const hub = new Hub({ dataRoot: join(root, 'host'),
    load: async () => ({ codexBackend: backend, claudeBackend: { id: 'claude' }, ACP_PRESETS: [] }) });
  const ops = commands(hub);
  t.after(async () => { await hub.dispose(); rmSync(root, { recursive: true, force: true }); });
  await hub.start({ backendId: 'codex', target: { kind: 'resume', sessionId: 'same', cwd } });
  const uploads = join(cwd, '.dsh-go', 'uploads');
  const key = 'codex/same', expectedInstanceId = (await hub.view(key)).instanceId;
  const guarded = signal => {
    const commandsForOwner = commands(hub, { attachmentOwner: () => signal });
    return message => run(commandsForOwner, { op: 'put-file', key, expectedInstanceId, ...message });
  };
  return { cwd, uploads, hub, guarded, put: (message = {}) => run(ops, { op: 'put-file', key, ...message }) };
}

for (const [name, Hub, commands, run] of [['host', HostHub, hostCommands, hostRun], ['bridge', BridgeHub, bridgeCommands, bridgeRun]]) {
  test(`${name}: discard and attachment closure affect only this owner's unfinished files`, async t => {
    const f = await fixture(t, Hub, commands, run);
    const a = new AbortController(), b = new AbortController();
    const put = f.guarded(a.signal), other = f.guarded(b.signal);
    const start = { name: 'file.bin', data: b64('x'), more: true };
    const { upload } = ok(await put(start));
    fails(await other({ upload, discard: true }), 'not-found');
    fails(await f.put({ ...start, upload }), 'not-found');
    assert.deepEqual(ok(await put({ upload, discard: true })), { discarded: true });
    assert.deepEqual(readdirSync(f.uploads), []);
    const mine = ok(await put(start));
    ok(await put({ ...start, ...mine, more: false }));
    fails(await put({ ...mine, discard: true }), 'not-found');
    ok(await put(start));
    const theirs = ok(await other(start));
    a.abort();
    fails(await put(start), 'bad-request');
    ok(await other({ ...start, ...theirs, more: false }));
    assert.deepEqual(readdirSync(f.uploads).sort(), ['file-2.bin', 'file.bin']);
  });

  test(`${name}: an old instance cannot write, send or claim a delivery after reopening the same key`, async t => {
    const f = await fixture(t, Hub, commands, run);
    const put = f.guarded(new AbortController().signal);
    await f.hub.close('codex/same');
    await f.hub.start({ backendId: 'codex', target: { kind: 'resume', sessionId: 'same', cwd: f.cwd } });
    fails(await put({ name: 'x', data: b64('x') }), 'not-live');
    fails(await put({ op: 'submit', input: { text: 'x', clientMessageId: 'x' } }), 'not-live');
    fails(await put({ op: 'submission', clientMessageId: 'x' }), 'not-live');
    assert.equal(existsSync(f.uploads), false);
  });

  test(`${name}: scoped uploads cannot follow a redirected session upload directory`, { skip: process.platform === 'win32' }, async t => {
    const f = await fixture(t, Hub, commands, run);
    const put = f.guarded(new AbortController().signal);
    mkdirSync(join(f.cwd, '.dsh-go'));
    symlinkSync(f.cwd, f.uploads);
    fails(await put({ name: 'escape', data: b64('x') }), 'bad-request');
    assert.equal(existsSync(join(f.cwd, 'escape')), false);
  });

  test(`${name}: a file lands in the session folder's uploads, kept out of git; a second of its name is numbered`, async t => {
    const f = await fixture(t, Hub, commands, run);
    const first = ok(await f.put({ name: 'notes.txt', data: b64('one') }));
    assert.equal(first.path, join(f.uploads, 'notes.txt'));
    assert.equal(readFileSync(first.path, 'utf8'), 'one');
    assert.equal(readFileSync(join(f.cwd, '.dsh-go', '.gitignore'), 'utf8'), '*\n');
    assert.equal(ok(await f.put({ name: 'notes.txt', data: b64('two') })).path, join(f.uploads, 'notes-2.txt'));
    assert.equal(readFileSync(first.path, 'utf8'), 'one');
  });

  test(`${name}: a name is never a path`, async t => {
    const f = await fixture(t, Hub, commands, run);
    assert.equal(ok(await f.put({ name: '../../escape/../evil.sh', data: b64('x') })).path, join(f.uploads, 'evil.sh'));
    assert.equal(ok(await f.put({ name: 'C:\\Users\\me\\report.pdf', data: b64('x') })).path, join(f.uploads, 'report.pdf'));
    for (const name of ['..', '/', 'a/..', '', 42]) fails(await f.put({ name, data: b64('x') }), 'bad-request');
    fails(await f.put({ name: 'a.txt' }), 'bad-request');
    assert.deepEqual(readdirSync(f.uploads).sort(), ['evil.sh', 'report.pdf']);
    assert.deepEqual(readdirSync(f.cwd), ['.dsh-go']);
  });

  test(`${name}: chunks join in order and only the last one publishes the file`, async t => {
    const f = await fixture(t, Hub, commands, run);
    const { upload } = ok(await f.put({ name: 'big.bin', data: b64('abc'), more: true }));
    assert.equal(existsSync(join(f.uploads, 'big.bin')), false);
    assert.deepEqual(ok(await f.put({ name: 'big.bin', data: b64('def'), upload, more: true })), { upload });
    assert.equal(ok(await f.put({ name: 'big.bin', data: b64('g'), upload })).path, join(f.uploads, 'big.bin'));
    assert.equal(readFileSync(join(f.uploads, 'big.bin'), 'utf8'), 'abcdefg');
    fails(await f.put({ name: 'big.bin', data: b64('h'), upload }), 'not-found');
    assert.deepEqual(readdirSync(f.uploads), ['big.bin']);
  });

  test(`${name}: closing the session drops an upload that never finished`, async t => {
    const f = await fixture(t, Hub, commands, run);
    ok(await f.put({ name: 'half.bin', data: b64('x'), more: true }));
    assert.equal(readdirSync(f.uploads).length, 1);
    await f.hub.dispose();
    assert.deepEqual(readdirSync(f.uploads), []);
    fails(await f.put({ name: 'late.txt', data: b64('x') }), 'not-live');
  });

  test(`${name}: failed file publication stays cleanup-owned without accepting another chunk`, {
    // This real I/O fixture relies on Linux's UTF-8 file-name byte limit.
    skip: process.platform !== 'linux',
  }, async t => {
    const f = await fixture(t, Hub, commands, run);
    const fileName = `${'文'.repeat(86)}.txt`; // 90 characters pass the API; 262 bytes cannot be renamed here.
    const { upload } = ok(await f.put({ name: fileName, data: b64('first'), more: true }));
    const final = await f.put({ name: fileName, data: b64('last'), upload });
    fails(final, 'failed');
    assert.match(final.error.message, /ENAMETOOLONG/);
    const part = () => readdirSync(f.uploads).filter(file => file.endsWith('.part')).map(file => readFileSync(join(f.uploads, file), 'utf8'));
    assert.deepEqual(part(), ['firstlast']);
    fails(await f.put({ name: fileName, data: b64('again'), upload, more: true }), 'not-found');
    assert.deepEqual(part(), ['firstlast'], 'a finished upload cannot append the final data twice');
    await f.hub.dispose();
    assert.deepEqual(readdirSync(f.uploads), []);
  });
}
