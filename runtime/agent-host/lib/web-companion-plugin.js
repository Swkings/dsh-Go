// Only the manual store APIs. No session tooling, recall bindings or prompt hooks.
import { mkdir } from 'node:fs/promises';
import { homedir } from 'node:os';
import { join, resolve } from 'node:path';
import { CompanionError, MAX_BODY_BYTES, invalid, ioError } from './companion/schema.js';
import { createCompanionStore } from './companion/store.js';
import { claimInstall } from './instance.js';
import { registerOwner, send } from './web-owner.js';

export const name = 'dsh-go-companion';
const root = '/dsh-go/v1/companion';

async function readJson(req) {
  if (String(req.headers['content-type']).split(';', 1)[0].trim().toLowerCase() !== 'application/json') {
    throw new CompanionError(415, 'content-type', 'Content-Type must be application/json');
  }
  let size = 0;
  const chunks = [];
  try {
    for await (const chunk of req) {
      size += chunk.length;
      if (size <= MAX_BODY_BYTES) chunks.push(chunk);
    }
  } catch { throw invalid(); }
  if (size > MAX_BODY_BYTES) throw new CompanionError(413, 'too-large', 'Companion request body is too large');
  try { return JSON.parse(new TextDecoder('utf-8', { fatal: true }).decode(Buffer.concat(chunks))); }
  catch { throw invalid(); }
}

export function apply(ctx) {
  ctx.inject(['webServer'], web => {
    const home = process.env.DSH_HOME?.trim() || join(homedir(), '.dsh');
    const dir = resolve(home, 'companion');
    const store = createCompanionStore({ filePath: join(dir, 'state.json') });
    let closed = false;
    web.effect(() => () => { closed = true; }, 'dsh-go-companion: requests');
    const routes = [
      ['', store.getSnapshot],
      ['/events', null, store.event],
      ['/memories', store.getMemories, store.upsertMemory],
      ['/memories/delete', null, store.deleteMemory],
      ['/memories/clear', null, store.clearMemories],
      ['/context', null, store.getContext],
      ['/export', store.exportData],
    ];
    for (const [path, get, post] of routes) {
      registerOwner(web, root + path, async (req, res, signal) => {
        const active = () => !closed && !signal.aborted && !res.destroyed && !req.socket?.destroyed;
        try {
          const run = req.method === 'GET' ? get : req.method === 'POST' ? post : null;
          if (!run) throw new CompanionError(405, 'invalid-request', 'Method not allowed');
          let body;
          if (req.method === 'POST') body = await readJson(req);
          else req.resume();
          if (!active()) return;
          // The original store's queue is process-local. Managed web processes
          // sharing a DSH_HOME must also serialize the first GET (lazy creation).
          await mkdir(dir, { recursive: true, mode: 0o700 });
          const release = await claimInstall(join(dir, '.state.lock'), { timeoutMs: 2000 });
          let result;
          try {
            if (!active()) return;
            result = await run(body);
          } finally { await release(); }
          if (active()) send(res, 200, result);
        } catch (error) {
          req.resume();
          const failure = error instanceof CompanionError ? error : error.code === 'install-lock-timeout'
            ? new CompanionError(503, 'unavailable', 'Companion store is busy') : ioError();
          if (active()) send(res, failure.status, { error: { code: failure.code, message: failure.message } });
        }
      });
    }
  });
}
