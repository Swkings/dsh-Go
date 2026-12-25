// Exercise the actual Worker handlers and SQLite schema on a loopback socket.
// The test process substitutes the Durable Object namespace and alarm service.
import { registerHooks } from "node:module"
import { createServer } from "node:http"
import { buffer } from "node:stream/consumers"
import { SqliteDoStorage } from "../../../services/share-worker/test/sqlite-do-storage.ts"

registerHooks({
  resolve(name, context, next) {
    return next(name.startsWith("./") && !name.endsWith(".ts") ? name + ".ts" : name, context)
  },
})
const { BlindMailbox, fishMailbox } = await import("../../../services/share-worker/src/blind-mailbox.ts")
const { FishMailQuota } = await import("../../../services/share-worker/src/fish-mail-quota.ts")

function namespace(Type) {
  const instances = new Map()
  return {
    idFromName: name => name,
    get(id) {
      if (!instances.has(id)) {
        const storage = new SqliteDoStorage()
        storage.db.exec("CREATE TABLE kv (key TEXT PRIMARY KEY, value TEXT)")
        storage.kv = {
          get(key) {
            const row = storage.db.prepare("SELECT value FROM kv WHERE key=?").get(key)
            return row && JSON.parse(row.value)
          },
          put: (key, value) => storage.db.prepare("INSERT OR REPLACE INTO kv VALUES (?,?)").run(key, JSON.stringify(value)),
          delete: key => storage.db.prepare("DELETE FROM kv WHERE key=?").run(key),
        }
        storage.setAlarm = async () => {}
        storage.deleteAll = async () => {
          storage.db.close()
          instances.delete(id)
        }
        instances.set(id, new Type({ storage }))
      }
      return { fetch: (url, init) => instances.get(id).fetch(new Request(url, init)) }
    },
  }
}

const env = { BLIND_MAILBOX: namespace(BlindMailbox), FISH_MAIL_QUOTA: namespace(FishMailQuota) }
const server = createServer(async (req, res) => {
  const body = await buffer(req)
  const request = new Request("https://go.chimneys.ai" + req.url, {
    method: req.method,
    headers: { ...req.headers, "CF-Connecting-IP": "192.0.2.1" },
    body: body.length ? body : undefined,
  })
  const result = await fishMailbox(request, env)
  res.writeHead(result.status, Object.fromEntries(result.headers))
  res.end(Buffer.from(await result.arrayBuffer()))
})
server.listen(0, "127.0.0.1", () => console.log(server.address().port))
