import assert from "node:assert/strict"
import { randomUUID } from "node:crypto"
import { readFileSync } from "node:fs"
import { stripTypeScriptTypes } from "node:module"
import test from "node:test"

const source = readFileSync(new URL("./app/entry/src/main/ets/DocumentShare.ets", import.meta.url), "utf8")
const { DocumentShare } = await import(
  "data:text/javascript;base64," + Buffer.from(stripTypeScriptTypes(source)).toString("base64")
)
const launch = { launchReasonMessage: "ReasonMessage_SystemShare" }
const want = { action: "ohos.want.action.sendData", uri: "dshgo://open/companion", parameters: launch }
const receive = read => DocumentShare.receive(want, launch, read, randomUUID)

function open(t) {
  const messages = []
  const page = new DocumentShare(raw => messages.push(JSON.parse(raw)))
  t.after(() => {
    page.close()
    DocumentShare.foreground(false)
  })
  return {
    page,
    messages,
    pending: async () => (await page.execute("share.pending")).id,
    preview: id => page.execute("share.preview", id),
  }
}

test("a cold system launch is only read after confirmation, a warm offer can be cancelled", async t => {
  let reads = 0
  const read = async input => {
    assert.equal(input, want)
    reads++
    return [{ utd: "general.plain-text", content: " hello " }, { utd: "general.text", content: " world" }]
  }
  assert.equal(DocumentShare.receive(want, {}, read, randomUUID), false)
  const initial = receive(null)
  assert.equal(initial, true)
  assert.equal(receive(read), true)
  const { page, messages, pending, preview } = open(t)
  assert.equal(await pending(), "")
  DocumentShare.foreground(true)
  const first = await pending()
  assert.match(first, /^text:[a-f0-9-]{36}$/)
  assert.equal(reads, 0)
  assert.deepEqual(await preview(first), { id: first, text: "hello\n\nworld", title: "" })
  assert.equal(await pending(), "")
  assert.equal((await preview(first)).error, "share/stale")
  receive(read)
  const second = await pending()
  assert.notEqual(first, second)
  assert.equal((await page.execute("share.cancel", first)).error, "share/stale")
  assert.deepEqual(await page.execute("share.cancel", second), { id: second })
  assert.equal(await pending(), "")
  assert.equal(reads, 1)
  assert.deepEqual(messages, [{ event: "mobile:replay" }, { event: "mobile:replay" }])
})

test("a previous Want cannot reach a replacement, backgrounded or reloaded document", async t => {
  const { page, pending, preview } = open(t)
  DocumentShare.foreground(true)
  for (const retire of [() => receive(assert.fail), () => DocumentShare.foreground(false), () => page.close()]) {
    const read = Promise.withResolvers()
    receive(() => read.promise)
    const id = await pending()
    assert.ok(id)
    const result = preview(id)
    retire()
    read.resolve([{ utd: "general.text", content: "retired" }])
    assert.deepEqual(await result, { id: "", error: "share/stale" })
    DocumentShare.foreground(true)
    assert.notEqual(await pending(), id)
  }
  const next = open(t)
  assert.equal(await next.pending(), "")
  receive(assert.fail)
  page.close()
  assert.ok(await next.pending())
  assert.equal(await pending(), "")
})

test("only bounded text is accepted, with no file reads or provider details", async t => {
  const { pending, preview } = open(t)
  DocumentShare.foreground(true)
  for (const read of [
    async () => [{ utd: "general.text", content: "mixed", uri: "file://provider/file" }],
    async () => [{ utd: "general.text", content: "mixed" }, { utd: "general.file" }],
    async () => { throw new Error("private") },
  ]) {
    receive(read)
    const id = await pending()
    assert.deepEqual(await preview(id), { id, error: "share/read" })
  }
  const content = "😀".repeat(100000)
  receive(async () => [{ utd: "general.text", content }])
  assert.equal((await preview(await pending())).text, content)
  receive(async () => [{ utd: "general.text", content }, { utd: "general.text", content: "x" }])
  assert.equal((await preview(await pending())).error, "share/too-large")
})
