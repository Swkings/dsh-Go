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
  const pending = new Map()
  const events = new Map()
  let index = 0
  const channel = addon.open(raw => {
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
  }, ...native)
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

if (!launch) {
  test("ArkWeb bindings admit only direct-client methods and stop at close", {timeout: 5000}, async t => {
    assert.throws(() => addon.open(null), /ohos\/listener/)
    assert.throws(() => addon.open(() => {}, null), /ohos\/listener/)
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
} else {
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
