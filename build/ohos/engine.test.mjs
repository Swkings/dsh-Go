import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import { createRequire, stripTypeScriptTypes } from "node:module"
import test from "node:test"
import { setImmediate } from "node:timers/promises"

const moduleURL = (file, adapt = text => text) => {
  const source = readFileSync(new URL(file, import.meta.url), "utf8")
  return "data:text/javascript;base64," + Buffer.from(adapt(stripTypeScriptTypes(source))).toString("base64")
}
const core = moduleURL("../../app/ohos/entry/src/main/ets/runtime/RuntimeCore.ets")
const { RuntimeChannelError } = await import(core)
const { EngineDriver } = await import(moduleURL("./engine/EngineDriver.ets", text =>
  text.replace("./runtime/RuntimeCore", core),
))

function runtime(phase) {
  const record = new Map(Object.entries({
    phase, nodeVersion: "24", dshVersion: "1", token: "private", baseUrl: "http://127.0.0.1:3080", error: "private",
  }))
  return {
    record,
    async initialize() {},
    collect() {},
    snapshot: () => record,
    current: () => record.get("phase") !== "notInstalled",
    async install(dropKept) {
      assert.equal(dropKept, false)
      record.set("phase", "installed")
    },
    async start(...options) {
      assert.deepEqual(options, [null, false, null, false])
      record.set("phase", "starting")
      record.set("launchSpawned", true)
    },
    async stop() { record.set("phase", "installed") },
  }
}

function open(controller) {
  let receive, result
  const driver = new EngineDriver(controller, callback => {
    receive = callback
    return {
      complete(raw) {
        const reply = JSON.parse(raw)
        assert.equal(reply.id, "call")
        result = reply.state
      },
      close() {},
    }
  })
  const call = async action => {
    result = null
    receive(JSON.stringify({ id: "call", action }))
    await setImmediate()
    return result
  }
  return { call, driver }
}

test("embedded host preserves installed/current and restart-only state after Node exits", async () => {
  const controller = runtime("notInstalled")
  const { call } = open(controller)
  assert.equal((await call("status")).current, false)
  assert.equal((await call("install")).current, true)
  assert.equal((await call("start")).phase, "starting")
  controller.record.set("phase", "running")
  const publicState = await call("status")
  assert.deepEqual(publicState, {
    phase: "ready", method: "ohos-embedded", current: true, dsh: "1", node: "24", error: "",
  })
  const login = await call("credentials")
  assert.equal(login.port, 3080)
  assert.equal(login.token, "private")
  controller.record.set("baseUrl", "http://other.example:8080")
  assert.equal((await call("credentials")).token, undefined)
  assert.equal((await call("stop")).phase, "restart")
  assert.equal((await call("credentials")).token, undefined)
})

test("host failures use stable codes and an unconfirmed stop keeps the running engine visible", async () => {
  const controller = runtime("running")
  const { call } = open(controller)
  controller.stop = async () => { throw new Error("private") }
  const status = await call("stop")
  assert.equal(status.phase, "ready")
  assert.equal(status.error, "mobile/ohos-stop")
  controller.record.set("phase", "error")
  controller.install = async () => { throw new RuntimeChannelError("ohos_restart_required", "private") }
  assert.equal((await call("install")).phase, "restart")
  controller.start = async () => { throw new Error("private") }
  assert.equal((await call("start")).error, "mobile/ohos-runtime")
})

test("closing the document drops pending replies and queued commands without stopping Node", async () => {
  const controller = runtime("notInstalled")
  const { call, driver } = open(controller)
  const pending = call("install")
  driver.close()
  assert.equal(await pending, null)
  assert.equal(await call("start"), null)
  assert.equal(controller.record.get("phase"), "installed")
  assert.equal(driver.send("{}"), false)
})

function protection(overrides = {}) {
  const controller = runtime("running")
  const state = new Map(Object.entries({
    supported: true, permissionStatus: "eligible", taskEnabled: false,
    taskActive: false, cleanupPending: false, error: null, extra: "private", ...overrides,
  }))
  const changes = []
  controller.backgroundProtection = async () => state
  controller.setBackgroundProtection = async enabled => {
    changes.push(enabled)
    return state.set("taskEnabled", enabled)
  }
  controller.snapshot = () => assert.fail("protection must never read the launch snapshot")
  return { controller, state, changes, ...open(controller) }
}

test("a saved preference is distinct from an OS task and a pending release", async () => {
  const { call, state, changes } = protection()
  assert.deepEqual(await call("background-enable"), {
    supported: true, permissionStatus: "eligible", taskEnabled: true,
    taskActive: false, cleanupPending: false, error: "",
  })
  state.set("taskActive", true)
  assert.equal((await call("background")).taskActive, true)
  state.set("cleanupPending", true)
  const stopped = await call("background-disable")
  assert.equal(stopped.taskEnabled, false)
  assert.equal(stopped.cleanupPending, true)
  await call("background-enable")
  assert.deepEqual(changes, [true, false])
})

test("ineligible builds cannot enable task keeping; disabling remains available", async () => {
  for (const permissionStatus of ["permission_required", "eligibility_required", "mode_unsupported", "unsupported", "unknown"]) {
    const { state, call, changes } = protection({ permissionStatus })
    assert.equal((await call("background-enable")).taskEnabled, false)
    state.set("taskEnabled", true)
    assert.equal((await call("background-disable")).taskEnabled, false)
    assert.deepEqual(changes, [false])
  }
})

test("background errors are bounded, and retiring a document aborts an unfinished eligibility check", async () => {
  const { state, controller, changes, call, driver } = protection({ error: "ohos_background_storage_failed" })
  assert.equal((await call("background")).error, "mobile/ohos-background-storage")
  controller.backgroundProtection = async () => { throw new Error("private") }
  assert.equal((await call("background")).error, "mobile/ohos-background")
  const wait = Promise.withResolvers()
  controller.backgroundProtection = () => wait.promise
  const pending = call("background-enable")
  driver.close()
  wait.resolve(state.set("error", null))
  assert.equal(await pending, null)
  assert.deepEqual(changes, [])
})

test("native channel accepts the ArkTS state and filters the public reply through Wails", {
  skip: !process.env.DSH_ARK_TEST_MODULE, timeout: 5000,
}, async t => {
  const addon = createRequire(import.meta.url)(process.env.DSH_ARK_TEST_MODULE)
  const bindings = readFileSync(new URL("../../frontend/bindings/github.com/Swkings/dsh-Go/internal/desktop/service.ts", import.meta.url), "utf8")
  const method = Number(bindings.match(/export function MobileEngine\([^\n]*\n\s*return \$Call\.ByID\((\d+)/)[1])
  const { controller, state } = protection()
  controller.snapshot = () => controller.record
  let deliver
  const driver = new EngineDriver(controller, receive => addon.open(raw => deliver(raw), receive))
  t.after(() => driver.close())
  const request = async action => {
    const reply = new Promise(resolve => { deliver = resolve })
    assert.ok(driver.send(JSON.stringify({id: action, method, args: [action]})))
    const result = JSON.parse(await reply)
    assert.equal(result.id, action)
    assert.equal(result.error, undefined)
    return result.result
  }
  const status = await request("status")
  assert.equal(status.method, "ohos-embedded")
  assert.equal(status.phase, "ready")
  assert.equal(status.token, undefined)
  assert.deepEqual(await request("background-enable"), {
    supported: true, permissionStatus: "eligible", taskEnabled: true,
    taskActive: false, cleanupPending: false, error: "",
  })
  state.set("taskActive", true)
  assert.equal((await request("background")).taskActive, true)
  assert.equal((await request("background-disable")).taskEnabled, false)
})
