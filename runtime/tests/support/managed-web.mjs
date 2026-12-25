import assert from 'node:assert/strict';
import { copyFile, mkdir, mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { PassThrough, Readable } from 'node:stream';
import { pathToFileURL } from 'node:url';

// Match the Wails overlay without modifying the standalone Agent Host package.
export async function stageManaged(t, feature, bridge) {
  const dir = await mkdtemp(join(tmpdir(), 'dsh-' + feature + '-'));
  t.after(() => rm(dir, { recursive: true, force: true }));
  await mkdir(join(dir, 'companion'));
  await writeFile(join(dir, 'package.json'), '{"type":"module"}');
  const plugin = 'web-' + feature + '-plugin.js';
  for (const name of [plugin, 'web-owner.js', 'instance.js']) {
    await copyFile(new URL('../../agent-host/lib/' + name, import.meta.url), join(dir, name));
  }
  for (const name of ['companion/request-admission.js', ...bridge]) {
    await copyFile(new URL('../../bridge/dsh-go-bridge/lib/' + name, import.meta.url), join(dir, name));
  }
  return { plugin: pathToFileURL(join(dir, plugin)).href, home: join(dir, 'profile') };
}

export async function mountManaged(plugin, get) {
  const { apply } = await import(plugin);
  const routes = new Map(), effects = [];
  const dispose = () => effects.splice(0).reverse().forEach(stop => stop());
  apply({
    inject(deps, setup) {
      assert.deepEqual(deps, ['webServer']);
      setup({
        get,
        effect(start) { effects.push(start()); },
        webServer: { register(route) {
          assert.equal(route.kind, 'exact');
          assert.equal(route.auth, 'required');
          routes.set(route.path, route.handler);
          return () => routes.delete(route.path);
        } },
      });
    },
  });
  async function request(path, peer, { body, method = body ? 'POST' : 'GET', type = 'application/json' } = {}) {
    const req = Readable.from(body ? [body] : []);
    req.method = method;
    req.headers = { 'content-type': type };
    req.complete = true;
    const res = new PassThrough();
    res.writeHead = status => { res.status = status; };
    await routes.get(path)(req, res, peer);
    return { status: res.status, body: res.read(), destroyed: res.destroyed };
  }
  return { routes, request, dispose };
}
