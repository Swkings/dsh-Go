// The Wails install stages these two original bridge files next to the
// managed-web plugin. No DSH service, media device or upstream is contacted.
import assert from 'node:assert/strict';
import { mkdtemp, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { test } from 'node:test';
import { createWebHive } from '../agent-host/lib/web-hive.js';
import { mountManaged, stageManaged } from './support/managed-web.mjs';

const root = '/dsh-go/v1/speech';
const owner = signal => ({ principal: { kind: 'owner' }, signal });

test('standalone Agent Host keeps its original web overlay', async t => {
  const directory = await mkdtemp(join(tmpdir(), 'dsh-hive-'));
  const hive = createWebHive(directory);
  t.after(async () => {
    await hive.close();
    await rm(directory, { recursive: true, force: true });
  });
  await hive.start({});
  const rows = JSON.parse(await readFile(hive.patch, 'utf8'));
  assert.deepEqual(rows.flatMap(row => row.insert.map(plugin => plugin.id)), ['dsh-go-hive']);
});

async function fixture(t, fetch) {
  const { plugin } = await stageManaged(t, 'speech', ['speech.js']);
  t.mock.method(globalThis, 'fetch', fetch);
  const credentials = { resolve: t.mock.fn(() => ({ value: 'local-fixture-only' })) };
  const host = await mountManaged(plugin, name => name === 'credentials' ? credentials : undefined);
  t.after(host.dispose);
  async function request(peer, path = '') {
    const isASR = path === '/asr';
    const body = !path ? undefined : isASR ? Buffer.alloc(8) : Buffer.from('{"text":"placeholder"}');
    return host.request(root + path, peer, { body, type: isASR ? 'audio/wav' : 'application/json' });
  }
  return { ...host, request, credentials };
}

test('only live owners can reach the three speech endpoints', async t => {
  const f = await fixture(t, async url => url.endsWith('/tts')
    ? new Response(new Uint8Array(8), { headers: { 'content-type': 'audio/pcm' } })
    : Response.json({ text: 'placeholder', duration_ms: 0 }));
  assert.deepEqual([...f.routes.keys()], [root, root + '/tts', root + '/asr']);
  const signal = new AbortController().signal;
  for (const path of ['', '/tts', '/asr']) {
    assert.equal((await f.request(undefined, path)).status, 503);
    assert.equal((await f.request(owner(AbortSignal.abort()), path)).status, 401);
    assert.equal((await f.request({ principal: { kind: 'guest' }, signal }, path)).status, 403);
  }
  assert.equal(f.credentials.resolve.mock.callCount(), 0);
  assert.equal(globalThis.fetch.mock.callCount(), 0);
  assert.deepEqual(JSON.parse((await f.request(owner(signal))).body), { v: 1, credential: 'api-key' });
  assert.deepEqual((await f.request(owner(signal), '/tts')).body, Buffer.alloc(8));
  assert.deepEqual(JSON.parse((await f.request(owner(signal), '/asr')).body), { text: 'placeholder', duration_ms: 0 });
  assert.equal(globalThis.fetch.mock.callCount(), 2);
  f.dispose();
  assert.equal(f.routes.size, 0);
});

test('revoking the owner or unloading the plugin interrupts the pending route', { timeout: 5000 }, async t => {
  let started;
  const f = await fixture(t, async (_, { signal }) => {
    started.resolve(signal);
    return new Promise(() => {});
  });
  for (const revoke of [true, false]) {
    started = Promise.withResolvers();
    const peer = new AbortController();
    const response = f.request(owner(peer.signal), '/tts');
    const upstream = await started.promise;
    if (revoke) peer.abort();
    else f.dispose();
    assert.equal((await response).destroyed, true);
    assert.equal(upstream.aborted, true);
  }
});
