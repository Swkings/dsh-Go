import assert from 'node:assert/strict';
import { cp, mkdir, mkdtemp, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import test from 'node:test';
import { pathToFileURL } from 'node:url';

// Reproduce the Wails installer's merged lib directory. The standalone
// agent-host package has no native plugin SDK and must still load as before.
test('managed SDK routes only admit owner reads and do not take over an existing bridge', async t => {
  const root = await mkdtemp(join(tmpdir(), 'host-panels-'));
  t.after(() => rm(root, { recursive: true, force: true }));
  const host = new URL('../agent-host/', import.meta.url);
  const bridge = new URL('../bridge/dsh-go-bridge/lib/', import.meta.url);
  await mkdir(join(root, 'lib/companion'), { recursive: true });
  for (const file of ['package.json', 'lib/web-native-plugin.js', 'lib/web-owner.js']) {
    await cp(new URL(file, host), join(root, file));
  }
  for (const file of ['native', 'companion/request-admission.js']) {
    await cp(new URL(file, bridge), join(root, 'lib', file), { recursive: true });
  }
  const { apply } = await import(pathToFileURL(join(root, 'lib/web-native-plugin.js')));
  const routes = new Map();
  const dispose = [];
  let service;
  const ctx = {
    inject(keys, use) { use(ctx); },
    effect(start) { dispose.push(start()); },
    on() {},
    get(key) { if (key === 'dshGo') return service; },
    provide(key, value) {
      assert.equal(key, 'dshGo');
      assert.equal(service, undefined);
      service = value;
    },
    webServer: {
      register(route) {
        assert.equal(route.auth, 'required');
        routes.set(route.path, route);
        return () => routes.delete(route.path);
      },
    },
  };
  apply(ctx);
  apply(ctx);
  assert.ok(service);
  assert.deepEqual([...routes.keys()], ['/dsh-go/v1/contributions', '/dsh-go/v1/views']);
  for (const [route, kind] of [['contributions', 'exact'], ['views', 'prefix']]) {
    const { handler, path, kind: match } = routes.get('/dsh-go/v1/' + route);
    assert.equal(match, kind);
    const controller = new AbortController();
    async function status(method, kind, url = path) {
      let code;
      const peer = kind && { principal: { kind }, signal: controller.signal };
      await handler({ method, url }, { writeHead(n) { code = n; }, end() {} }, peer);
      return code;
    }
    assert.equal(await status('GET'), 503);
    assert.equal(await status('GET', 'guest'), 403);
    assert.equal(await status('POST', 'owner'), 405);
    assert.equal(await status('GET', 'owner', '/dsh-go/v1/views/../invoke'), 404);
    controller.abort();
    assert.equal(await status('GET', 'owner'), 401);
  }
  for (const close of dispose.reverse()) close();
  assert.equal(routes.size, 0);
});
