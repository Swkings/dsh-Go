import { requestAdmission } from './companion/request-admission.js';

export function send(res, status, body) {
  res.writeHead(status, { 'cache-control': 'no-store', 'x-content-type-options': 'nosniff',
    'content-type': 'application/json; charset=utf-8' });
  res.end(JSON.stringify(body));
}

export function registerOwner(web, path, handle, kind = 'exact') {
  web.effect(() => web.webServer.register({
    kind, path, auth: 'required',
    async handler(req, res, peer) {
      // No legacy unauthenticated handler on an unpatched desktop host.
      if (!peer) return send(res, 503);
      const admission = requestAdmission(web, req, peer);
      if (admission.rejection) return send(res, admission.rejection);
      if (admission.peer.principal.kind !== 'owner') return send(res, 403);
      const revoke = () => res.destroy();
      peer.signal.addEventListener('abort', revoke, { once: true });
      try { await handle(req, res, peer.signal); }
      finally { peer.signal.removeEventListener('abort', revoke); }
    },
  }), path);
}
