import assert from 'node:assert/strict';
import { execFile } from 'node:child_process';
import { stat, readFile, readdir, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import { test } from 'node:test';
import { setTimeout as delay } from 'node:timers/promises';
import { promisify } from 'node:util';
import { claimInstall } from '../agent-host/lib/instance.js';
import { mountManaged, stageManaged } from './support/managed-web.mjs';

const root = '/dsh-go/v1/companion';
const owner = (signal = new AbortController().signal) => ({ principal: { kind: 'owner' }, signal });
const event = state => Buffer.from(JSON.stringify({ storeId: state.storeId, expectedRevision: state.revision, type: 'pet' }));

async function fixture(t) {
  const { plugin, home } = await stageManaged(t, 'companion',
    ['store', 'schema', 'state', 'recall-selector'].map(name => 'companion/' + name + '.js'));
  const previous = process.env.DSH_HOME;
  process.env.DSH_HOME = home;
  t.after(() => {
    if (previous === undefined) delete process.env.DSH_HOME;
    else process.env.DSH_HOME = previous;
  });
  const host = await mountManaged(plugin);
  t.after(host.dispose);
  const dir = join(home, 'companion');
  const state = async () => JSON.parse((await host.request(root, owner())).body);
  return { ...host, plugin, home, dir, state, file: join(dir, 'state.json'), lock: join(dir, '.state.lock') };
}

test('manual companion routes require a live owner before accessing DSH_HOME', async t => {
  const f = await fixture(t);
  const suffixes = ['', '/events', '/memories', '/memories/delete', '/memories/clear', '/context', '/export'];
  assert.deepEqual([...f.routes.keys()], suffixes.map(suffix => root + suffix));
  for (const path of f.routes.keys()) {
    assert.equal((await f.request(path)).status, 503);
    assert.equal((await f.request(path, owner(AbortSignal.abort()))).status, 401);
    assert.equal((await f.request(path, { ...owner(), principal: { kind: 'guest' } })).status, 403);
  }
  await assert.rejects(stat(f.dir), { code: 'ENOENT' });
  f.dispose();
  assert.equal(f.routes.size, 0);
});

test('malformed requests and corrupt stores retain the original companion error contract', async t => {
  const f = await fixture(t);
  for (const [options, status, code] of [
    [{ method: 'DELETE' }, 405, 'invalid-request'],
    [{ body: Buffer.from('{}'), type: 'text/plain' }, 415, 'content-type'],
    [{ body: Buffer.alloc(16 * 1024 + 1) }, 413, 'too-large'],
    [{ body: Buffer.from([0x22, 0xff, 0x22]) }, 400, 'invalid-request'],
    [{ body: Buffer.from('{}') }, 400, 'invalid-request'],
  ]) {
    const res = await f.request(root + '/events', owner(), options);
    assert.equal(res.status, status);
    assert.equal(JSON.parse(res.body).error.code, 'companion/' + code);
  }
  await assert.rejects(stat(f.file), { code: 'ENOENT' });
  const initial = await f.state();
  const mismatch = await f.request(root + '/events', owner(), { body: event({ ...initial, storeId: '00000000-0000-4000-8000-000000000001' }) });
  assert.equal(mismatch.status, 409);
  assert.equal(JSON.parse(mismatch.body).error.code, 'companion/store-changed');
  await writeFile(f.file, 'corrupt');
  const res = await f.request(root, owner());
  assert.equal(res.status, 503);
  assert.equal(JSON.parse(res.body).error.code, 'companion/corrupt-store');
  assert.equal(await readFile(f.file, 'utf8'), 'corrupt');
});

async function waitForContenders(dir, count) {
  const until = Date.now() + 1500;
  while (Date.now() < until) {
    if ((await readdir(dir)).filter(name => name.startsWith('.state.lock.')).length === count) return;
    await delay(10);
  }
  assert.fail('managed requests did not wait for the active owner of the store lock');
}

test('revoking access before acquiring the store lock cancels a fully read request', async t => {
  const f = await fixture(t);
  const body = event(await f.state());
  const release = await claimInstall(f.lock);
  const controller = new AbortController();
  const pending = f.request(root + '/events', owner(controller.signal), { body });
  try {
    await waitForContenders(f.dir, 1);
    controller.abort();
  } finally { await release(); }
  assert.equal((await pending).destroyed, true);
  assert.equal((await f.state()).revision, 0);
});

test('a busy store fails closed without stealing a live process lock', { timeout: 8000 }, async t => {
  const f = await fixture(t);
  const body = event(await f.state());
  const release = await claimInstall(f.lock);
  try {
    const res = await f.request(root + '/events', owner(), { body });
    assert.equal(res.status, 503);
    assert.equal(JSON.parse(res.body).error.code, 'companion/unavailable');
    assert.ok((await stat(f.lock)).isFile());
  } finally { await release(); }
  assert.equal((await f.state()).revision, 0);
});

test('two managed web processes sharing DSH_HOME cannot both commit the same revision', async t => {
  const f = await fixture(t);
  const body = event(await f.state());
  const script = `
    import { writeFile } from 'node:fs/promises';
    import { join } from 'node:path';
    import { mountManaged } from '${new URL('./support/managed-web.mjs', import.meta.url).href}';
    const host = await mountManaged(process.argv[1]);
    const peer = { principal: { kind: 'owner' }, signal: new AbortController().signal };
    const res = await host.request('${root}/events', peer, { body: Buffer.from(process.argv[2]) });
    await writeFile(join(process.env.DSH_HOME, 'response'), String(res.status));
    host.dispose();
  `;
  const release = await claimInstall(f.lock);
  const child = promisify(execFile)(process.execPath, ['--input-type=module', '-e', script, f.plugin, body.toString()],
    { env: { HOME: f.home, USERPROFILE: f.home, DSH_HOME: f.home }, timeout: 5000 });
  const local = f.request(root + '/events', owner(), { body });
  const results = Promise.all([child, local]);
  try { await waitForContenders(f.dir, 2); }
  finally { await release(); }
  const [, current] = await results;
  const other = Number(await readFile(join(f.home, 'response'), 'utf8'));
  assert.deepEqual([other, current.status].sort(), [200, 409]);
  assert.equal((await f.state()).revision, 1);
  assert.deepEqual(await readdir(f.dir), ['state.json']);
});
