import assert from "node:assert/strict"
import { spawnSync } from "node:child_process"
import { constants, readFileSync } from "node:fs"
import fs from "node:fs/promises"
import { stripTypeScriptTypes } from "node:module"
import { tmpdir } from "node:os"
import { join } from "node:path"
import test from "node:test"
import { setImmediate } from "node:timers/promises"
import { runInNewContext } from "node:vm"

// Exercise the same snapshot, expiry and FormKit filtering code as the staged
// HAP, with a private Linux directory and no Flutter plugin or real forms.
const source = path => stripTypeScriptTypes(readFileSync(new URL(path + ".ets", import.meta.url), "utf8"))
  .replace(/^import .*$/gm, "").replace(/^export /gm, "")
const code = [
  ...["Data", "Forms", "Store"].map(s => source("../../app/ohos/entry/src/main/ets/companion/CompanionWidget" + s)),
  ...["DocumentWidget", "DraftChannel"].map(s => source("./app/entry/src/main/ets/" + s)),
  "({ DocumentWidget, DraftChannel, widgetView })",
].join("\n")
const failed = "companion/widget-failed"

async function fixture(t, local = false) {
  const root = await fs.mkdtemp(join(tmpdir(), "oh-companion-"))
  const app = {
    filesDir: root, applicationInfo: { name: "io.github.swkings.dshgo" },
    resourceManager: {
      getStringByNameSync(key) {
        const label = { snack: "在吃点心", rest: "在软垫上歇着", play: "在玩泡泡", idle: "在发呆" }[
          key.replace(/^companion_widget_status_/, "")
        ]
        assert.ok(label)
        return label
      },
    },
  }
  const handles = new Map()
  t.after(async () => {
    await fs.rm(root, { recursive: true, force: true })
    assert.equal(handles.size, 0)
  })
  function translate(error) {
    if (error.code === "ENOENT") error.code = 13900002
    if (error.code === "EEXIST") error.code = 13900015
    throw error
  }
  const io = {
    OpenMode: {
      CREATE: constants.O_CREAT, WRITE_ONLY: constants.O_WRONLY, READ_ONLY: constants.O_RDONLY,
      READ_WRITE: constants.O_RDWR, NOFOLLOW: constants.O_NOFOLLOW, TRUNC: constants.O_TRUNC, DIR: constants.O_DIRECTORY,
    },
    mkdir: path => fs.mkdir(path).catch(translate),
    lstat: fs.lstat, rename: fs.rename,
    async open(path, flags) {
      const file = await fs.open(path, flags, 0o600).catch(translate)
      handles.set(file.fd, file)
      return { fd: file.fd, tryLock(exclusive) {
        assert.equal(exclusive, true)
        const locked = spawnSync("python3", ["-I", "-c", "import fcntl; fcntl.flock(3, fcntl.LOCK_EX | fcntl.LOCK_NB)"],
          { stdio: ["ignore", "pipe", "pipe", file.fd] })
        assert.equal(locked.status, 0)
      } }
    },
    stat: fd => handles.get(fd).stat(),
    read: async (fd, data, { offset, length }) => (await handles.get(fd).read(Buffer.from(data), 0, length, offset)).bytesRead,
    write: async (fd, data, { offset }) => (await handles.get(fd).write(Buffer.from(data), 0, data.byteLength, offset)).bytesWritten,
    fsync: fd => handles.get(fd).sync(),
    async close({ fd }) { await handles.get(fd).close(); handles.delete(fd) },
  }
  const util = {
    TextEncoder: class { encodeInto(text) { return new TextEncoder().encode(text) } },
    TextDecoder: { create: (enc, opts) => ({ decodeToString: bytes => new TextDecoder(enc, opts).decode(bytes) }) },
  }
  const own = { bundleName: app.applicationInfo.name, moduleName: "entry", abilityName: "CompanionFormAbility",
    formName: "companion_room", formId: "own" }
  const forms = [own, ...["bundleName", "moduleName", "abilityName", "formName"].map(key =>
    ({ ...own, [key]: "foreign", formId: "foreign" }))]
  const updates = [], receipts = []
  const provider = {
    getPublishedRunningFormInfos: async () => forms,
    updateForm: async (id, data) => updates.push({ id, data }),
  }
  const now = new Date(2025, 2, 4, 12).getTime()
  class Clock extends Date {
    constructor() { super(now) }
    static now() { return now }
  }
  const { DraftChannel, DocumentWidget, widgetView } = runInNewContext(code, {
    fs: io, util, formProvider: provider, formBindingData: { createFormBindingData: data => data }, Date: Clock,
  })
  let receive, sequence = 0
  const pending = new Map()
  const channel = new DraftChannel(null, (callback, hasEngine) => {
    assert.equal(hasEngine, local)
    receive = callback
    return {
      complete(raw) {
        const reply = JSON.parse(raw)
        assert.deepEqual(Object.keys(reply), ["id", "state"])
        receipts.push(reply.state)
        pending.get(reply.id)(reply.state)
        pending.delete(reply.id)
        return true
      },
      close() {}, send: assert.fail,
    }
  }, local ? assert.fail : null, undefined, undefined, new DocumentWidget(app))
  t.after(() => channel.close())
  const send = value => new Promise(resolve => {
    const id = String(++sequence)
    pending.set(id, resolve)
    receive(JSON.stringify({ id, action: "widget.update", value: typeof value === "string" ? value : JSON.stringify(value) }))
  })
  const path = join(root, "companion-widget", "snapshot.json")
  return { channel, updates, receipts, forms, provider, send, widgetView, now, path,
    snapshot: async () => JSON.parse(await fs.readFile(path, "utf8")) }
}

test("both HAPs publish only the localized activity to their own forms and observe local expiry", async t => {
  for (const local of [false, true]) {
    const f = await fixture(t, local)
    assert.equal(await f.send({ activity: "snack", remainingMs: 45000 }), "saved")
    const data = await f.snapshot()
    assert.deepEqual(data, { activity: "snack", status: "在吃点心", untilMs: f.now + 45000 })
    assert.equal(f.updates.length, 1)
    assert.equal(f.updates[0].id, "own")
    const view = f.updates[0].data
    assert.equal(view.status, data.status)
    assert.equal(view.line + view.name + view.pearls, "")
    assert.equal(view.nameDefault, true)
    assert.equal(view.openUri, "dshgo://open/companion")
    assert.equal(f.widgetView(data, new Date(data.untilMs)).statusDefault, "waiting")
    assert.equal(f.widgetView(data, new Date(f.now + 12 * 3600000)).statusDefault, "asleep")
    await fs.writeFile(f.path, JSON.stringify({ name: "private", bond: 3, line: "private", saidAt: f.now }))
    assert.equal(await f.send({ activity: "play", remainingMs: 90000 }), "saved")
    assert.deepEqual(await f.snapshot(), { activity: "play", status: "在玩泡泡", untilMs: f.now + 90000 })
    assert.equal(await f.send({ activity: "rest", remainingMs: 8000 }), "saved")
    assert.equal(f.updates.at(-1).data.status, "在软垫上歇着")
    f.forms.length = 0
    assert.equal(await f.send({ activity: "idle", remainingMs: 0 }), "saved")
    assert.equal((await f.snapshot()).activity, "idle")
  }
})

test("malformed values and private fields cannot reach the snapshot or cards", async t => {
  const f = await fixture(t)
  const valid = { activity: "play", remainingMs: 1000 }
  for (const value of [undefined, null, "{", [], {}, { ...valid, activity: "private" },
    ...["status", "line", "memoryArchiveId", "openUri", "bond"].map(key => ({ ...valid, [key]: "private" })),
    ...[-1, 1.5, "123", Number.MAX_SAFE_INTEGER].map(remainingMs => ({ ...valid, remainingMs }))]) {
    assert.equal(await f.send(value), failed)
  }
  await assert.rejects(f.snapshot(), { code: "ENOENT" })
  assert.equal(f.updates.length, 0)
})

test("store and provider errors have a fixed receipt, and retirement drops late replies", async t => {
  const f = await fixture(t)
  const value = { activity: "rest", remainingMs: 1000 }
  f.provider.updateForm = async () => { throw new Error("private provider detail") }
  assert.equal(await f.send(value), failed)
  assert.equal((await f.snapshot()).activity, "rest")
  await fs.writeFile(f.path, "{")
  assert.equal(await f.send(value), failed)
  await fs.writeFile(f.path, JSON.stringify({ memoryArchiveId: "private", memoryControlRevision: 4 }))
  assert.equal(await f.send(value), failed)
  await fs.unlink(f.path)
  const gate = Promise.withResolvers(), started = Promise.withResolvers()
  f.provider.updateForm = () => { started.resolve(); return gate.promise }
  f.send(value)
  await started.promise
  f.channel.close()
  gate.resolve()
  await setImmediate()
  assert.deepEqual(f.receipts, [failed, failed, failed])
})
