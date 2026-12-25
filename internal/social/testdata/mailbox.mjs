// Exercise the actual Worker handlers and SQLite schema on a loopback socket.
// The test process substitutes the Durable Object namespace and alarm service.
import { registerHooks } from "node:module"
import { generateKeyPairSync } from "node:crypto"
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
const { WhaleIslandRegistry, claimWhaleIsland, whaleIslandStats, whaleIslandAttestKey } =
  await import("../../../services/share-worker/src/whale-island.ts")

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

const env = {
  BLIND_MAILBOX: namespace(BlindMailbox),
  FISH_MAIL_QUOTA: namespace(FishMailQuota),
  WHALE_ISLAND_REGISTRY: namespace(WhaleIslandRegistry),
  ISLAND_ATTEST_KEY: generateKeyPairSync("ed25519").privateKey.export({ type: "pkcs8", format: "der" }).toString("base64url"),
}
// Never pass the fixture request to a real GitHub server.
async function github(url, init) {
  if (init.method !== "GET" || init.redirect !== "manual") return new Response(null, { status: 400 })
  if (url === "https://api.github.com/user") return Response.json({ id: 23, login: "neighbor" })
  if (url === "https://api.github.com/user/starred/ccch1mneyyy/dsh-go") return new Response(null, { status: 204 })
  return new Response(null, { status: 404 })
}
function route(path, request) {
  if (path === "/api/island/v1/attest-key") return whaleIslandAttestKey(request, env)
  if (path === "/api/island/claim") return claimWhaleIsland(request, env, github)
  if (path === "/api/island/stats") return whaleIslandStats(request, env)
  return fishMailbox(request, env)
}
const server = createServer(async (req, res) => {
  const body = await buffer(req)
  const request = new Request("https://go.chimneys.ai" + req.url, {
    method: req.method,
    headers: { ...req.headers, "CF-Connecting-IP": "192.0.2.1" },
    body: body.length ? body : undefined,
  })
  const result = await route(req.url, request)
  res.writeHead(result.status, Object.fromEntries(result.headers))
  res.end(Buffer.from(await result.arrayBuffer()))
})
server.listen(0, "127.0.0.1", () => console.log(server.address().port))
