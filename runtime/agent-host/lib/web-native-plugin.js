// Only Wails-managed DSH versions include the SDK modules. The desktop
// service exposes the catalogue and read-only views, with no invoke or stream.
import { readFileSync } from 'node:fs';
import { registerOwner, send } from './web-owner.js';
import { NativeCore } from './native/core.js';
import { effectiveLimits } from './native/limits.js';
import { createNativeRoutes } from './native/routes.js';

export const name = 'dsh-go-native';
const version = JSON.parse(readFileSync(new URL('../package.json', import.meta.url), 'utf8')).version;
const catalogue = '/dsh-go/v1/contributions';
const views = '/dsh-go/v1/views';

export function apply(ctx) {
  if (ctx.get('dshGo')) return;
  const core = new NativeCore(ctx, effectiveLimits(), version);
  ctx.effect(() => () => core.dispose(), 'dsh-go-native: registry');
  ctx.provide('dshGo', core.service);
  ctx.on('internal/plugin', () => core.markDirty());
  ctx.on('internal/status', () => core.markDirty());
  ctx.inject(['webServer'], web => {
    const routes = createNativeRoutes(core);
    web.effect(() => () => routes.dispose(), 'dsh-go-native: views');
    function read(req, res) {
      if (req.method !== 'GET') return send(res, 405);
      const url = new URL(req.url, 'http://localhost');
      const path = url.pathname;
      if (path !== catalogue && !path.startsWith(views + '/')) return send(res, 404);
      return routes.handle(req, res, path, url);
    }
    registerOwner(web, catalogue, read);
    registerOwner(web, views, read, 'prefix');
  });
}
