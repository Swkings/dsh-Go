import assert from "node:assert/strict"
import fs from "node:fs/promises"
import { constants, readFileSync } from "node:fs"
import { stripTypeScriptTypes } from "node:module"
import { tmpdir } from "node:os"
import { join } from "node:path"
import test from "node:test"
import { runInNewContext } from "node:vm"
import { setImmediate } from "node:timers/promises"

const source = file => stripTypeScriptTypes(readFileSync(
  new URL("./app/entry/src/main/ets/" + file + ".ets", import.meta.url), "utf8"))
const { DraftChannel } = await import("data:text/javascript;base64," + Buffer.from(source("DraftChannel")).toString("base64"))
const code = source("DocumentExport").replace(/^import .*$/gm, "").replace("export class", "class")

// Real temporary files exercise the production ArkTS copy loop. Only the
// SDK picker and fs signatures are adapted to the Linux test process.
async function prepare(t, options = {}) {
  const cacheDir = await fs.mkdtemp(join(tmpdir(), "ark-export-"))
  const dir = join(cacheDir, "dsh-document-export")
  const name = "对话记录 1.txt"
  const input = join(dir, name), output = join(cacheDir, "chosen")
  const uri = "file://docs/selected"
  const data = Buffer.from("abc🐳".repeat(95000))
  await fs.mkdir(dir)
  await fs.writeFile(input, data)
  await fs.writeFile(output, "original")
  const handles = new Map(), picks = [], opens = [], replies = []
  t.after(async () => {
    await fs.rm(cacheDir, {recursive: true, force: true})
    assert.equal(handles.size, 0)
  })
  const api = {
    OpenMode: {
      NOFOLLOW: constants.O_NOFOLLOW, NONBLOCK: constants.O_NONBLOCK, READ_ONLY: constants.O_RDONLY,
      READ_WRITE: constants.O_RDWR, TRUNC: constants.O_TRUNC,
    },
    lstat: fs.lstat,
    async open(path, flags) {
      opens.push(path)
      if (path !== input && path !== uri) throw new Error("unexpected path")
      const file = await fs.open(path === uri ? output : path, flags)
      handles.set(file.fd, file)
      return file
    },
    stat: fd => handles.get(fd).stat(),
    async read(fd, data, {offset, length}) {
      if (options.shortRead) return 0
      return (await handles.get(fd).read(Buffer.from(data), 0, Math.min(length, 40003), offset)).bytesRead
    },
    async write(fd, data, {offset}) {
      if (options.shortWrite) return 0
      const n = (await handles.get(fd).write(Buffer.from(data), 0, Math.min(data.byteLength, 8401), offset)).bytesWritten
      options.afterWrite?.()
      return n
    },
    fsync(fd) {
      if (options.failSync) throw new Error("private provider detail")
      return handles.get(fd).sync()
    },
    async close(file) {
      handles.delete(file.fd)
      await file.close()
    },
  }
  const context = {cacheDir}
  const picker = {DocumentViewPicker: class {
    constructor(owner) { assert.equal(context, owner) }
    async save({newFileNames}) {
      picks.push(...newFileNames)
      return options.pick ? options.pick(uri) : [uri]
    }
  }}
  const documents = runInNewContext(code + "\nnew DocumentExport(context)", {context, fs: api, picker, ArrayBuffer})
  let receive
  const channel = new DraftChannel(null, callback => {
    receive = callback
    return {complete: raw => replies.push(JSON.parse(raw)), close() {}}
  }, null, documents)
  t.after(() => channel.close())
  const send = (action, value) => receive(JSON.stringify({id: "native", action, value}))
  return {cacheDir, dir, name, input, output, uri, data, picks, opens, replies, handles, channel, documents, send}
}

test("private native receipts use only the cache directory and the picker-selected URI", async t => {
  const f = await prepare(t)
  f.send("export.cache")
  assert.deepEqual(f.replies.pop(), {id: "native", state: f.cacheDir})
  f.send("export.save", f.name)
  await waitFor(() => f.replies.length === 1)
  assert.deepEqual(f.replies, [{id: "native", state: "saved"}])
  assert.deepEqual(f.picks, [f.name])
  assert.deepEqual(f.opens, [f.input, f.uri])
  assert.ok(f.data.equals(await fs.readFile(f.output)))
})

test("non-leaf names and symlinks cannot reach a picker", async t => {
  const f = await prepare(t)
  for (const name of ["", ".", "..", "/absolute", "../file", "dir/file", "dir\\file", "nul\0.txt"]) {
    assert.equal(await f.documents.save(name, () => true), "share/dialog")
  }
  assert.deepEqual(f.opens, [])
  await fs.unlink(f.input)
  await fs.symlink(f.output, f.input)
  assert.equal(await f.documents.save(f.name, () => true), "share/write")
  await fs.rm(f.dir, {recursive: true})
  await fs.symlink(f.cacheDir, f.dir)
  assert.equal(await f.documents.save(f.name, () => true), "share/write")
  assert.deepEqual(f.picks, [])
  assert.equal(await fs.readFile(f.output, "utf8"), "original")
})

test("cancellation and failures return fixed states without a second picker", async t => {
  const options = {pick: () => []}
  const f = await prepare(t, options)
  const save = () => f.documents.save(f.name, () => true)
  assert.equal(await save(), "cancelled")
  options.pick = () => { throw new Error("private dialog detail") }
  assert.equal(await save(), "share/dialog")
  assert.equal(await fs.readFile(f.output, "utf8"), "original")
  delete options.pick
  for (const fault of ["shortRead", "shortWrite", "failSync"]) {
    options[fault] = true
    assert.equal(await save(), "share/write")
    delete options[fault]
  }
  assert.equal(f.picks.length, 5)
})

async function waitFor(done) {
  const deadline = Date.now() + 3000
  while (!done()) {
    if (Date.now() >= deadline) throw new Error("native completion timed out")
    await setImmediate()
  }
}

test("retiring the document while the picker is open prevents a stale write", async t => {
  const choice = Promise.withResolvers()
  const f = await prepare(t, {pick: () => choice.promise})
  f.send("export.save", f.name)
  await waitFor(() => f.picks.length === 1)
  f.channel.close()
  await fs.unlink(f.input)
  await fs.writeFile(f.input, "next document")
  choice.resolve([f.uri])
  await waitFor(() => f.handles.size === 0)
  assert.deepEqual(f.opens, [f.input])
  assert.deepEqual(f.replies, [])
  assert.equal(await fs.readFile(f.output, "utf8"), "original")
})

test("retiring during a partial write stops further chunks", async t => {
  let writes = 0
  const f = await prepare(t, {afterWrite() { writes++; f.channel.close() }})
  f.send("export.save", f.name)
  await waitFor(() => writes > 0 && f.handles.size === 0)
  assert.equal(writes, 1)
  assert.deepEqual(f.replies, [])
})
