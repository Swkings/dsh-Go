const assert = require("node:assert/strict")
const fs = require("node:fs")
const path = require("node:path")
const { test } = require("node:test")
const addon = require(process.argv[2])
const launch = fs.readFileSync(0, "utf8")

const bindings = fs.readFileSync(
  path.join(__dirname, "../../frontend/bindings/github.com/Swkings/dsh-Go/internal/desktop/service.ts"),
  "utf8",
)
const ids = new Map(
  Array.from(bindings.matchAll(/export function (\w+)\([^\n]*\n\s*return \$Call\.ByID\((\d+)/g),
    ([, name, id]) => [name, Number(id)]),
)

function open(t, ...native) {
  return page(t, listener => addon.open(listener, ...native))
}

function page(t, create) {
  const pending = new Map()
  const events = new Map()
  let index = 0
  const channel = create(raw => {
    const reply = JSON.parse(raw)
    if (reply.event) {
      const recipient = events.get(reply.event)
      if (recipient && (!recipient.type || recipient.type === reply.data.type)) {
        recipient.resolve(reply.data)
        events.delete(reply.event)
      }
      return
    }
    assert.ok(pending.has(reply.id))
    pending.get(reply.id)(reply)
    pending.delete(reply.id)
  })
  t.after(() => channel.close())
  return {
    channel,
    event: (name, type) => new Promise(resolve => events.set(name, {type, resolve})),
    call: async (name, ...args) => {
      const id = "视图-" + ++index
      assert.ok(ids.has(name), "missing binding for " + name)
      const reply = await new Promise(resolve => {
        pending.set(id, resolve)
        assert.ok(channel.send(JSON.stringify({id, method: ids.get(name), args})))
      })
      if (reply.error) throw new Error(reply.error)
      return reply.result
    },
  }
}

async function drafts(t) {
  const {secretsFixture} = await import("../../runtime/tests/ohos/secrets-fixture.mjs")
  const {stripTypeScriptTypes} = require("node:module")
  const fixture = await secretsFixture(t, {}, (filesDir, api) => {
    const file = path.resolve(__dirname, "../../app/ohos/entry/src/main/ets/plugins/SecretVault.ets")
    const source = stripTypeScriptTypes(fs.readFileSync(file, "utf8")).replace(/^import .*$/gm, "").replace(/^export /gm, "")
    return require("node:vm").runInNewContext(source + "\nnew SecretVault(filesDir)", {
      filesDir, fs: api["@ohos.file.fs"].default, util: api["@ohos.util"].default, hilog: api["@ohos.hilog"].default,
      ...api["@kit.UniversalKeystoreKit"], ...api["@kit.CryptoArchitectureKit"], Uint8Array, ArrayBuffer,
    }, {filename: file})
  })
  const vault = fixture.vault
  const text = fs.readFileSync(path.join(__dirname, "app/entry/src/main/ets/DraftChannel.ets"), "utf8")
  const source = stripTypeScriptTypes(text)
  const {DraftChannel} = await import("data:text/javascript;base64," + Buffer.from(source).toString("base64"))
  const document = (engine = null) => page(t, listener => new DraftChannel(vault,
    (receive, hasEngine) => addon.open(listener, receive, hasEngine), engine))
  return {fixture, vault, DraftChannel, document}
}

if (!launch) {
  test("ArkWeb bindings admit only direct-client methods and stop at close", {timeout: 5000}, async t => {
    assert.throws(() => addon.open(null), /ohos\/listener/)
    assert.throws(() => addon.open(() => {}, null), /ohos\/listener/)
    assert.throws(() => addon.open(() => {}, () => {}, "true"), /ohos\/listener/)
    const {call, channel} = open(t)
    assert.equal(await call("HasMobileEngine"), false)
    assert.equal((await call("MobileEngine", "status")).phase, "unavailable")
    for (const invalid of [null, "{}", "bad json", '{"id":1}']) assert.equal(channel.send(invalid), false)
    await Promise.all([
      assert.rejects(call("Sessions"), /dsh\/disconnected/),
      assert.rejects(call("Connect", {}), /ohos\/invalid-arguments/),
      assert.rejects(call("Engine", "start"), /ohos\/unsupported/),
      assert.rejects(call("Credential", "", ""), /ohos\/unsupported/),
    ])
    assert.equal(await call("Disconnect"), null)
    channel.close()
    assert.equal(channel.send('{"id":"late","method":1}'), false)
  })
  test("native engine commands use one private receipt per request", {timeout: 5000}, async t => {
    const {call, channel} = open(t, raw => {
      const {id, action} = JSON.parse(raw)
      assert.equal(action, "status")
      const result = JSON.stringify({id, state: {phase: "ready", token: "example", port: 1234}})
      assert.equal(channel.complete(result), true)
      assert.equal(channel.complete(result), false)
    })
    assert.equal(await call("HasMobileEngine"), true)
    await assert.rejects(call("MobileEngine", "credentials"), /mobile\/invalid-action/)
    await assert.rejects(call("MobileEngine", "direct"), /mobile\/invalid-action/)
    const state = await call("MobileEngine", "status")
    assert.ok(state.phase === "ready" && !("token" in state) && !("port" in state))
    channel.close()
    assert.equal(channel.complete("{}"), false)
  })

  test("a private vault does not enable the local engine or permit other records", {timeout: 10000}, async t => {
    const {fixture, vault, DraftChannel, document} = await drafts(t)
    const {call} = document()
    assert.equal(await call("HasMobileEngine"), false)
    assert.equal((await call("MobileEngine", "status")).phase, "unavailable")
    for (const action of ["draft.read", "draft.write", "draft.delete"]) {
      await assert.rejects(call("MobileEngine", action))
    }
    let receive, done
    const driver = new DraftChannel(vault, (handler, hasEngine) => {
      receive = handler
      assert.equal(hasEngine, false)
      return {complete(raw) { done(JSON.parse(raw).state); return true }, close() {}}
    }, null)
    t.after(() => driver.close())
    const send = action => new Promise(resolve => {
      done = resolve
      receive(JSON.stringify({id: "test", action, key: "other", value: "草稿"}))
    })
    assert.equal((await send("draft.read")).value, null)
    assert.equal(fixture.keys.size, 0)
    assert.equal((await send("draft.recover")).ok, false)
    assert.equal((await send("draft.write")).ok, true)
    assert.equal((await send("draft.read")).value, "草稿")
    assert.deepEqual(Object.fromEntries(await vault.readAll(() => {})), {"wails.chat-drafts-v1": "草稿"})
    assert.equal((await send("draft.delete")).ok, true)
    assert.equal((await send("draft.read")).value, null)
  })
} else {
  test("direct and local draft scopes survive new documents without leaking through native receipts", {timeout: 20000}, async t => {
    const {document, fixture} = await drafts(t)
    const remote = document()
    await remote.call("Connect", launch)
    const before = await remote.call("LoadDrafts")
    assert.equal(before.texts.length, 0)
    const changes = [{id: "", text: "输入中的草稿🙂".repeat(5000)}]
    await remote.call("SaveDrafts", before.scope, changes)
    assert.equal(fs.readFileSync(fixture.vaultPath).includes(Buffer.from("草稿")), false)
    remote.channel.close()

    const local = document(raw => {
      const {id, action} = JSON.parse(raw)
      assert.equal(action, "credentials")
      const url = new URL(launch)
      const state = {phase: "ready", port: Number(url.port), token: url.searchParams.get("token")}
      assert.equal(local.channel.complete(JSON.stringify({id, state})), true)
    })
    assert.equal(await local.call("HasMobileEngine"), true)
    await local.call("ConnectMobile")
    const mobile = await local.call("LoadDrafts")
    assert.deepEqual(mobile.texts, [])
    await local.call("SaveDrafts", mobile.scope, [{id: "", text: "phone"}])
    local.channel.close()

    const restored = document()
    await restored.call("Connect", launch)
    const after = await restored.call("LoadDrafts")
    assert.notEqual(before.scope, after.scope)
    assert.deepEqual(after.texts, changes)
    await assert.rejects(restored.call("SaveDrafts", before.scope, changes), /dsh\/disconnected/)
    const bytes = fs.readFileSync(fixture.vaultPath)
    bytes[bytes.length - 1] ^= 1
    fs.writeFileSync(fixture.vaultPath, bytes)
    await assert.rejects(restored.call("LoadDrafts"), /^Error: vault\/unavailable$/)
    await assert.rejects(restored.call("SaveDrafts", after.scope, changes), /^Error: vault\/unavailable$/)
    assert.ok(bytes.equals(fs.readFileSync(fixture.vaultPath)))
  })

  test("retiring an ArkWeb document during HUKS encryption prevents publication", {timeout: 10000}, async t => {
    const {document, fixture} = await drafts(t)
    const retired = document()
    await retired.call("Connect", launch)
    const {scope} = await retired.call("LoadDrafts")
    const entered = Promise.withResolvers(), release = Promise.withResolvers()
    fixture.change({beforeFinish: async ({encrypt}) => {
      if (encrypt) { entered.resolve(); await release.promise }
    }})
    void retired.call("SaveDrafts", scope, [{id: "", text: "pending"}])
    await entered.promise
    retired.channel.close()
    release.resolve()
    const current = document()
    await current.call("Connect", launch)
    assert.deepEqual((await current.call("LoadDrafts")).texts, [])
    assert.equal(fs.existsSync(fixture.vaultPath), false)
  })

  test("private native login reaches the isolated engine without a launch URL in the web request", {timeout: 10000}, async t => {
    const url = new URL(launch)
    const {call, channel} = open(t, raw => {
      const {id, action} = JSON.parse(raw)
      assert.equal(action, "credentials")
      const state = {phase: "ready", port: Number(url.port), token: url.searchParams.get("token")}
      assert.ok(channel.complete(JSON.stringify({id, state})))
    })
    assert.equal(await call("ConnectMobile"), "手机 DSH")
    assert.ok(Array.isArray(await call("Sessions")))
    await call("Disconnect")
  })

  test("ArkWeb native adapter connects to an isolated DSH and relays events", {timeout: 30000}, async t => {
    const {call, event} = open(t)
    await call("Connect", launch)
    await assert.rejects(open(t).call("Sessions"), /dsh\/disconnected/)
    const id = await call("Create", process.env.HOME, "")
    assert.ok(id)
    assert.ok((await call("Sessions")).some(session => session.sessionId === id))
    const baseline = event("tool:work")
    await call("Subscribe", "work", "workspace/follow", {})
    assert.equal((await baseline).value.type, "baseline")
    await call("Unsubscribe", "work")
    const chat = event("chat", "snapshot")
    await call("Watch", id, -1)
    const snapshot = await chat
    assert.equal(snapshot.type, "snapshot")
    assert.equal(snapshot.sessionId, id)
    await call("Cancel", id)
    await call("Unwatch")
    await call("Disconnect")
    await assert.rejects(call("Sessions"), /dsh\/disconnected/)
  })
}
