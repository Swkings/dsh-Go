import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { createRequire, stripTypeScriptTypes } from "node:module"
import test from "node:test"
import { setImmediate } from "node:timers/promises"
import { runInNewContext } from "node:vm"

// Exercise the exact non-UI ArkTS source. The N-API attachment is optional
// here so a navigation test does not require an OHOS SDK or native compiler.
const source = readFileSync(new URL("./app/entry/src/main/ets/DocumentBridge.ets", import.meta.url), "utf8")
const encoded = Buffer.from(stripTypeScriptTypes(source)).toString("base64")
const { DocumentBridge, PAGE_URL, PROXY_PERMISSION, allowDocument } = await import(
  "data:text/javascript;base64," + encoded
)
const message = '");window.dshReceive("injected");//</script>\n\u2028\u2029\u0000\\😀'

test("card links open only the bundled companion room, on cold and warm launch", async () => {
  const events = []
  const window = {dispatchEvent: event => events.push(event.type)}
  let url = PAGE_URL
  const room = "dshgo://open/companion"
  const bridge = new DocumentBridge(assert.fail, () => url,
    async script => runInNewContext(script, {window, Event}), assert.fail)
  for (const link of [undefined, room + "?host=other", room + "/more", room + "#x", "dshgo://open/other"]) {
    DocumentBridge.route(link)
  }
  bridge.begin(PAGE_URL)
  bridge.loaded(PAGE_URL)
  assert.deepEqual(events, [])
  bridge.reset()
  DocumentBridge.route(room)
  bridge.begin(PAGE_URL)
  bridge.loaded("about:blank")
  assert.deepEqual(events, [])
  bridge.loaded(PAGE_URL)
  bridge.loaded(PAGE_URL)
  assert.equal(window.dshCompanionPending, true)
  assert.deepEqual(events, ["dsh:open-companion"])
  window.dshCompanionPending = false
  DocumentBridge.route(room)
  assert.equal(window.dshCompanionPending, true)
  url = "https://example.com/"
  DocumentBridge.route(room)
  DocumentBridge.forgetRoute()
  url = PAGE_URL
  bridge.begin(PAGE_URL)
  bridge.loaded(PAGE_URL)
  bridge.dispose()
  await setImmediate()
  assert.deepEqual(events, ["dsh:open-companion", "dsh:open-companion"])
})

test("only the bundled main document may call the proxy", () => {
  assert.equal(PAGE_URL, "resource://rawfile/web/index.html")
  assert.deepEqual(JSON.parse(PROXY_PERMISSION).javascriptProxyPermission, {
    urlPermissionList: [{ scheme: "resource", host: "rawfile", port: "", path: "web/index.html" }],
  })
  assert.ok(allowDocument(PAGE_URL, true))
  assert.equal(allowDocument(PAGE_URL, false), false)
  let opens = 0
  let current = PAGE_URL
  const bridge = new DocumentBridge(
    () => {
      opens++
    },
    () => current,
    assert.fail,
    assert.fail,
  )
  assert.equal(bridge.send("early"), false)
  for (const url of [
    "https://example.com",
    "file:///web/index.html",
    "data:,",
    PAGE_URL + "2",
    PAGE_URL + "?test",
    PAGE_URL + "#a",
  ]) {
    assert.equal(allowDocument(url, true), false)
    bridge.begin(url)
    assert.equal(bridge.send("blocked"), false)
  }
  bridge.begin(PAGE_URL)
  assert.equal(bridge.send({}), false)
  current = "about:blank"
  assert.equal(bridge.send("blocked"), false)
  current = PAGE_URL
  assert.equal(bridge.send("stale"), false)
  assert.equal(opens, 0)
})

test("reload, renderer exit and window destruction retire each native channel exactly once", () => {
  const deliveries = []
  const listeners = []
  const sent = []
  let closes = 0
  const bridge = new DocumentBridge(
    (listener) => {
      listeners.push(listener)
      return { send: (raw) => !!sent.push(raw), close: () => closes++ }
    },
    () => PAGE_URL,
    (script) => runInNewContext(script, { window: { dshReceive: (raw) => deliveries.push(raw) } }),
    assert.fail,
  )
  bridge.begin(PAGE_URL)
  assert.ok(bridge.send("first"))
  assert.ok(bridge.send("second"))
  listeners[0](message)
  bridge.begin(PAGE_URL)
  assert.ok(bridge.send("reload"))
  listeners[0]("stale reply")
  listeners[1]("current reply")
  bridge.reset()
  assert.equal(bridge.send("renderer lost"), false)
  listeners[1]("renderer lost")
  bridge.begin(PAGE_URL)
  assert.ok(bridge.send("restored"))
  bridge.dispose()
  bridge.dispose()
  bridge.begin(PAGE_URL)
  assert.equal(bridge.send("destroyed"), false)
  listeners[2]("destroyed")
  assert.deepEqual(deliveries, [message, "current reply"])
  assert.deepEqual(sent, ["first", "second", "reload", "restored"])
  assert.equal(closes, 3)
})

function fixture(evaluate) {
  const sent = []
  const listeners = []
  let closed = 0
  let unavailable = 0
  const bridge = new DocumentBridge(
    (listener) => {
      listeners.push(listener)
      return { send: (raw) => !!sent.push(raw), close: () => closed++ }
    },
    () => PAGE_URL,
    (script) => runInNewContext(script, { window: { dshReceive: (raw) => evaluate(JSON.parse(raw)) } }),
    () => unavailable++,
  )
  bridge.begin(PAGE_URL)
  assert.ok(bridge.send("write"))
  return { bridge, sent, listeners, closed: () => closed, unavailable: () => unavailable }
}

test("a rejected reply delivers only its failure receipt and keeps the channel usable", async () => {
  const received = []
  const f = fixture(async (frame) => {
    if (frame.result === "oversized") throw new Error("private platform details")
    received.push(frame)
  })
  f.listeners[0](JSON.stringify({ id: message, result: "oversized" }))
  await setImmediate()
  assert.ok(f.bridge.send("next"))
  f.listeners[0](JSON.stringify({ id: "next", result: true }))
  assert.deepEqual(received, [
    { id: message, error: "ohos/encoding" },
    { id: "next", result: true },
  ])
  assert.deepEqual(f.sent, ["write", "next"])
  assert.equal(f.closed(), 0)
  assert.equal(f.unavailable(), 0)
})

test("a failed event or undeliverable receipt retires the channel and notifies the document once", async () => {
  for (const frame of [
    { event: "chat", data: {} },
    { id: "one", result: "large" },
  ]) {
    const received = []
    const f = fixture(async (value) => {
      if (value.error !== "ohos/bridge-unavailable") throw new Error("cannot deliver")
      received.push(value)
    })
    f.listeners[0](JSON.stringify(frame))
    f.listeners[0](JSON.stringify(frame))
    await setImmediate()
    assert.deepEqual(received, [{ error: "ohos/bridge-unavailable" }])
    assert.equal(f.bridge.send("late"), false)
    assert.deepEqual(f.sent, ["write"])
    assert.equal(f.closed(), 1)
    assert.equal(f.unavailable(), 0)
  }
})

test("the native recovery UI is reserved for a lost document notification", async () => {
  const f = fixture(() => {
    throw new Error("renderer IPC lost")
  })
  f.listeners[0](JSON.stringify({ id: "one", result: "large" }))
  await setImmediate()
  assert.equal(f.closed(), 1)
  assert.equal(f.unavailable(), 1)
  assert.deepEqual(f.sent, ["write"])
})

test("stale delivery failures cannot notify, retire or show recovery UI over a new document", async () => {
  for (const failure of [1, 2, 3]) {
    const delayed = Promise.withResolvers()
    let evaluations = 0
    const f = fixture(async () => {
      if (++evaluations === failure) return delayed.promise
      throw new Error("failed")
    })
    f.listeners[0](JSON.stringify({ id: "one", result: "old" }))
    await setImmediate()
    assert.equal(evaluations, failure)
    f.bridge.begin(PAGE_URL)
    assert.ok(f.bridge.send("current"))
    delayed.reject(new Error("late failure"))
    await setImmediate()
    assert.ok(f.bridge.send("next"))
    assert.equal(evaluations, failure)
    assert.equal(f.closed(), 1)
    assert.equal(f.unavailable(), 0)
    assert.deepEqual(f.sent, ["write", "current", "next"])
  }
})

const modulePath = process.env.DSH_ARK_TEST_MODULE
test(
  "real N-API and Wails replies pass through the ArkTS document channel",
  { skip: !modulePath, timeout: 5000 },
  async (t) => {
    const dsh = createRequire(import.meta.url)(modulePath)
    const reply = Promise.withResolvers()
    const bridge = new DocumentBridge(
      (listener) => dsh.open(listener),
      () => PAGE_URL,
      (script) =>
        runInNewContext(script, { window: { dshReceive: (raw) => reply.resolve(JSON.parse(raw)) } }),
      assert.fail,
    )
    t.after(() => bridge.dispose())
    bridge.begin(PAGE_URL)
    assert.equal(bridge.send("bad json"), false)
    assert.ok(bridge.send(JSON.stringify({ id: message, method: 0, args: [] })))
    assert.deepEqual(await reply.promise, { id: message, result: null, error: "ohos/unsupported" })
  },
)
