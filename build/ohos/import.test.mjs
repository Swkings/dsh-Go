import assert from "node:assert/strict"
import fs from "node:fs/promises"
import { constants, readFileSync } from "node:fs"
import { stripTypeScriptTypes } from "node:module"
import { tmpdir } from "node:os"
import { join } from "node:path"
import test from "node:test"
import { runInNewContext } from "node:vm"

const source = file => stripTypeScriptTypes(readFileSync(new URL(file, import.meta.url), "utf8"))
const ets = "./app/entry/src/main/ets/"
const { DraftChannel } = await import("data:text/javascript;base64," + Buffer.from(source(ets + "DraftChannel.ets")).toString("base64"))
const policy = source("../../app/ohos/entry/src/main/ets/plugins/WebFilePolicy.ets")
const code = (policy + "\n" + source(ets + "DocumentExport.ets")).replace(/^import .*$/gm, "").replace(/^export /gm, "")
class URI {
  constructor(raw) {
    const url = new URL(raw)
    this.scheme = url.protocol.slice(0, -1)
    this.authority = url.host
    this.path = url.pathname
  }
}
const empty = {name: "", error: ""}
const dialog = {name: "", error: "share/dialog"}
const failed = {name: "", error: "share/read"}

// FileKit gets the same flags and short I/O as on a device. Only the picker
// supplies a URI. The input and Go's staging directory are real private files.
async function prepare(t, name = "酒馆 预设 🐳.json") {
  const cacheDir = await fs.mkdtemp(join(tmpdir(), "ark-import-"))
  const context = {cacheDir, filesDir: join(cacheDir, "files")}
  const dir = "dsh-import-318002"
  const folder = join(cacheDir, dir), output = join(folder, "input")
  const input = join(cacheDir, name)
  const uri = "file://docs/Downloads/" + encodeURIComponent(name)
  const handles = new Map(), picks = [], opens = [], replies = []
  t.after(async () => {
    await fs.rm(cacheDir, {recursive: true, force: true})
    assert.equal(handles.size, 0)
  })
  await fs.mkdir(folder)
  await fs.writeFile(input, "private")
  const api = {
    OpenMode: {
      READ_ONLY: constants.O_RDONLY, WRITE_ONLY: constants.O_WRONLY, NONBLOCK: constants.O_NONBLOCK,
      NOFOLLOW: constants.O_NOFOLLOW, CREATE: constants.O_CREAT, DIR: constants.O_DIRECTORY,
    },
    lstat: fs.lstat,
    listFile: async (path, options) => (await fs.readdir(path)).slice(0, options.listNum),
    async open(path, flags) {
      opens.push(path)
      if (![folder, output, uri].includes(path)) throw new Error("unselected path")
      const file = await fs.open(path === uri ? input : path, flags)
      handles.set(file.fd, file)
      return file
    },
    stat: fd => handles.get(fd).stat(),
    async read(fd, data, {offset, length}) {
      assert.ok(data.byteLength <= 256 * 1024)
      return (await handles.get(fd).read(Buffer.from(data), 0, Math.min(length, 73013), offset)).bytesRead
    },
    async write(fd, data, {offset}) {
      return (await handles.get(fd).write(Buffer.from(data), 0, Math.min(data.byteLength, 21113), offset)).bytesWritten
    },
    fsync: fd => handles.get(fd).sync(),
    async close(file) {
      handles.delete(file.fd)
      await file.close()
    },
  }
  const fileUri = {FileUri: class {
    constructor(uri) { this.name = decodeURIComponent(uri.split("/").pop()) }
  }}
  const picker = {
    DocumentSelectOptions: class {},
    DocumentSelectMode: {FILE: 1},
    DocumentViewPicker: class {
      constructor(owner) { assert.equal(context, owner) }
      async select(options) {
        const captured = {...options}
        if (options.fileSuffixFilters) captured.fileSuffixFilters = [...options.fileSuffixFilters]
        picks.push(captured)
        return picker.choose()
      }
    },
    choose: () => [uri],
  }
  const documents = runInNewContext(code + "\nnew DocumentExport(context)", {
    context, fs: api, picker, fileUri, uri: {URI}, ArrayBuffer,
  })
  let receive, pending
  const select = documents.select.bind(documents)
  documents.select = (...args) => pending = select(...args)
  const channel = new DraftChannel(null, callback => {
    receive = callback
    return {complete: raw => replies.push(JSON.parse(raw)), close() {}}
  }, null, documents)
  t.after(() => channel.close())
  const send = async (action, value) => {
    pending = undefined
    receive(JSON.stringify({id: "private", action, value}))
    await pending
    assert.equal(handles.size, 0)
  }
  const pick = async (request = {dir, kind: "preset"}) => {
    await send("import.pick", typeof request === "string" ? request : JSON.stringify(request))
    const reply = replies.pop()
    assert.equal(reply.id, "private")
    return reply.state
  }
  return {channel, api, context, picker, folder, name, input, uri, output, dir, picks, opens, replies, pick, send}
}

test("only the private base and chosen leaf name cross the native callback", async t => {
  const f = await prepare(t)
  await f.send("import.base")
  assert.deepEqual(f.replies.pop(), {id: "private", state: f.context.filesDir})
  const payload = Buffer.from("private🐳".repeat(54000))
  await fs.writeFile(f.input, payload)
  assert.deepEqual(await f.pick(), {name: f.name, error: ""})
  assert.deepEqual(f.opens, [f.folder, f.uri, f.output])
  assert.deepEqual(await fs.readdir(f.folder), ["input"])
  assert.ok(payload.equals(await fs.readFile(f.output)))
})

test("workspace uploads select one unrestricted file and keep its original leaf name", async t => {
  const f = await prepare(t, "工作区 报告 🐳")
  const request = {dir: f.dir, kind: "upload"}
  for (const extra of [{path: f.input}, {name: f.name}, {uri: f.uri}]) {
    assert.deepEqual(await f.pick({...request, ...extra}), dialog)
  }
  assert.deepEqual(f.picks, [])
  f.picker.choose = () => []
  assert.deepEqual(await f.pick(request), empty)
  assert.deepEqual(await fs.readdir(f.folder), [])
  assert.deepEqual(f.picks.pop(), {selectMode: 1, maxSelectNumber: 1})
  f.picker.choose = () => [f.uri]
  const payload = Buffer.from([0, 255, 1, 0])
  await fs.writeFile(f.input, payload)
  assert.deepEqual(await f.pick(request), {name: f.name, error: ""})
  assert.deepEqual(await fs.readdir(f.folder), ["input"])
  assert.deepEqual(await fs.readFile(f.output), payload)
})

test("workspace uploads reject files over 1 GiB before creating a private copy", async t => {
  const f = await prepare(t, "large.bin")
  await fs.truncate(f.input, 1024 ** 3 + 1)
  f.api.read = () => { throw new Error("unexpected read") }
  assert.deepEqual(await f.pick({dir: f.dir, kind: "upload"}), {name: "", error: "WORKSPACE_UPLOAD_TOO_LARGE"})
  assert.deepEqual(f.opens, [f.folder, f.uri])
  assert.deepEqual(await fs.readdir(f.folder), [])
})

test("cancelling an upload without closing ArkWeb stops the private copy before sync", async t => {
  const size = 3 * 1024 * 1024
  for (const cancelAt of [0, size / 2, size - 1]) {
    const f = await prepare(t, "upload.bin")
    await fs.truncate(f.input, size)
    const {read, write} = f.api
    let bytes = 0, syncs = 0
    f.api.read = async (...args) => {
      const count = await read(...args)
      bytes += count
      return count
    }
    f.api.write = async (fd, data, options) => {
      const count = await write(fd, data, options)
      // Go's cancelled picker removes just this request's staging directory.
      if (options.offset <= cancelAt && options.offset + count > cancelAt)
        await fs.rm(f.folder, {recursive: true})
      return count
    }
    f.api.fsync = async () => { syncs++ }
    assert.deepEqual(await f.pick({kind: "upload", dir: f.dir}), failed)
    assert.deepEqual({readAll: bytes === size, syncs}, {readAll: cancelAt === size - 1, syncs: 0})
    assert.equal((await fs.stat(f.input)).size, size)
  }
})

test("the supported kinds filter one document and cancelling leaves the stage empty", async t => {
  const f = await prepare(t)
  f.picker.choose = () => []
  for (const [kind, suffix] of Object.entries({
    card: ".json,.png,.charx", chat: ".jsonl", book: ".json", preset: ".json", script: ".json", pack: ".dshpack", backup: ".zip",
    preferences: ".json,.xml",
  })) {
    assert.deepEqual(await f.pick({kind, dir: f.dir}), empty)
    assert.deepEqual(f.picks.pop(), {selectMode: 1, maxSelectNumber: 1, fileSuffixFilters: [suffix]})
  }
  f.picker.choose = () => { throw new Error("private picker failure") }
  assert.deepEqual(await f.pick(), dialog)
  for (const result of [[f.input], [f.uri, f.uri], ["https://example.invalid/document"], ["file://" + f.input],
    ["file://docs/%2e%2e/b"], ["file://media/a%2fb"], ["file://docs/a%00b"], [f.uri + "?query"], [f.uri + "#fragment"]]) {
    f.picker.choose = () => result
    assert.deepEqual(await f.pick(), failed)
  }
  assert.deepEqual(await fs.readdir(f.folder), [])
  assert.ok(f.opens.every(path => path === f.folder))
})

test("a malformed request cannot supply a path, filename or picker URI", async t => {
  const f = await prepare(t)
  for (const dir of [null, "", "../" + f.dir, f.folder, "dsh-import-", "dsh-import-1/.", "dsh-import-2\\x", [f.dir]]) {
    assert.deepEqual(await f.pick({dir, kind: "book"}), dialog)
  }
  for (const bad of ["{", null, {}, {dir: f.dir, kind: "other"}, {dir: f.dir, kind: "card", uri: f.uri}]) {
    assert.deepEqual(await f.pick(bad), dialog)
  }
  assert.deepEqual(f.opens, [])
  assert.deepEqual(f.picks, [])
})

test("existing files, symlinks and replacing the staging directory never redirect writes", async t => {
  const f = await prepare(t)
  await fs.writeFile(f.output, "untouched")
  assert.deepEqual(await f.pick(), failed)
  assert.equal(await fs.readFile(f.output, "utf8"), "untouched")
  await fs.unlink(f.output)
  await fs.symlink(f.input, f.output)
  assert.deepEqual(await f.pick(), failed)
  assert.equal(await fs.readFile(f.input, "utf8"), "private")
  await fs.unlink(f.output)
  const other = f.folder + "-other"
  f.picker.choose = async () => {
    await fs.rename(f.folder, other)
    await fs.mkdir(f.folder)
    return [f.uri]
  }
  assert.deepEqual(await f.pick(), failed)
  assert.deepEqual(await fs.readdir(f.folder), [])
  assert.deepEqual(await fs.readdir(other), [])
  await fs.rmdir(f.folder)
  await fs.symlink(other, f.folder)
  assert.deepEqual(await f.pick(), failed)
  await fs.unlink(f.folder)
  assert.deepEqual(await f.pick(), failed)
  await assert.rejects(fs.lstat(f.folder), {code: "ENOENT"})
  assert.equal(f.picks.length, 3)
  assert.deepEqual(await fs.readdir(other), [])
})

test("a replacement input during copying never receives later chunks or a successful receipt", async t => {
  const f = await prepare(t)
  await fs.writeFile(f.input, Buffer.alloc(100000))
  const write = f.api.write
  f.api.write = async (fd, data, options) => {
    const count = await write(fd, data, options)
    if (options.offset === 0) {
      await fs.unlink(f.output)
      await fs.writeFile(f.output, "replacement")
    }
    return count
  }
  assert.deepEqual(await f.pick(), failed)
  assert.equal(await fs.readFile(f.output, "utf8"), "replacement")
})

test("unreadable documents, incomplete reads and provider errors only report share/read", async t => {
  const f = await prepare(t)
  await fs.rename(f.input, f.input + ".original")
  await fs.symlink(f.input + ".original", f.input)
  assert.deepEqual(await f.pick(), failed)
  await fs.unlink(f.input)
  assert.deepEqual(await f.pick(), failed)
  await fs.rename(f.input + ".original", f.input)
  const read = f.api.read
  f.api.read = () => 0
  assert.deepEqual(await f.pick(), failed)
  await fs.unlink(f.output)
  f.api.read = read
  f.api.fsync = () => { throw new Error("private provider error") }
  assert.deepEqual(await f.pick(), failed)
})

test("retiring the document drops stale results before picking and between short writes", async t => {
  for (const duringWrite of [false, true]) {
    const f = await prepare(t)
    if (duringWrite) {
      await fs.writeFile(f.input, Buffer.alloc(100000))
      const write = f.api.write
      f.api.write = async (...args) => {
        const count = await write(...args)
        f.channel.close()
        return count
      }
    } else {
      f.picker.choose = () => { f.channel.close(); return [f.uri] }
    }
    await f.send("import.pick", JSON.stringify({kind: "chat", dir: f.dir}))
    assert.deepEqual(f.replies, [])
    if (duringWrite) assert.equal((await fs.stat(f.output)).size, 21113)
    else assert.deepEqual(f.opens, [f.folder])
  }
})
