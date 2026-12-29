// @vitest-environment jsdom
import { expect, it, vi } from "vitest"
import { Draft } from "./composer"
import { sendFiles } from "./promptFiles"
import { readSharedDocuments } from "./sharedDocuments"
import { mergeSharedText } from "./shareText"

const api = vi.hoisted(() => ({ stagePromptFile: vi.fn(), sendWithFiles: vi.fn() }))
vi.mock("./api", () => ({ api }))
const readAttachment = vi.hoisted(() => vi.fn())
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({
  ReadSharedAttachment: readAttachment,
}))

it("keeps existing text, setup and attachments and puts long text into a local txt attachment", async () => {
  const draft = new Draft()
  draft.text = "earlier draft"
  draft.quote = "source"
  const file = new File(["one"], "one.txt")
  draft.files = [{ file }]
  const inline = "A".repeat(20000)
  expect(mergeSharedText(draft, inline)).toBe("")
  expect(draft.text).toBe("earlier draft\n\n" + inline)
  const long = "📁".repeat(10001)
  expect(mergeSharedText(draft, long)).toBe("")
  expect(draft.text).toBe("earlier draft\n\n" + inline)
  expect(draft.quote).toBe("source")
  expect(draft.files[0].file).toBe(file)
  const added = draft.files[1].file
  expect(added.name).toBe("分享的文字.txt")
  expect(added.type).toBe("text/plain")
  expect(added.size).toBe(40004)
})

it("rejects changes to an in-flight or unconfirmed send, and preserves existing files on overflow", () => {
  const draft = new Draft()
  draft.text = "keep"
  draft.sending = true
  expect(mergeSharedText(draft, "extra")).not.toBe("")
  draft.sending = false
  draft.requestID = "retry"
  expect(mergeSharedText(draft, "extra")).not.toBe("")
  draft.requestID = ""
  const long = "A".repeat(20001)
  draft.files = Array.from({ length: 9 }, () => ({ file: new File(["one"], "one.txt") }))
  expect(mergeSharedText(draft, long)).toContain("9")
  expect(draft.files.length).toBe(9)
  draft.files = [{ file: { size: 400 * 1024 * 1024 } as File }]
  expect(mergeSharedText(draft, long)).toContain("400")
  expect(draft.files).toHaveLength(1)
  expect(draft.text).toBe("keep")
})

it("enforces shared budgets before merging a caption and photos as one draft change", () => {
  const draft = new Draft()
  draft.text = "saved"
  const photo = { mediaType: "image/png", name: "image-1.png", data: "iVBORw==" }
  const nine = Array.from({ length: 9 }, () => photo)
  expect(mergeSharedText(draft, "X".repeat(20001), nine)).toContain("9")
  expect(draft.images).toEqual([])
  expect(draft.files).toEqual([])
  draft.files = [{ file: { size: 400 * 1024 * 1024 - 3 } as File }]
  expect(mergeSharedText(draft, "caption", [photo])).toContain("400")
  expect(draft.images).toEqual([])
  expect(draft.text).toBe("saved")
  draft.files = []
  expect(mergeSharedText(draft, "caption", nine)).toBe("")
  expect(draft.text).toBe("saved\n\ncaption")
  expect(draft.images).toHaveLength(9)
})

it("retains existing drafts and applies document count and size limits to the entire batch", () => {
  const draft = new Draft()
  draft.text = "prior"
  draft.quote = "citation"
  const old = { file: new File(["brief"], "prior.txt") }
  draft.files = [old]
  draft.images = [{ mediaType: "image/png", name: "image-1.png", data: "iVBORw==" }]
  const file = new File(["a,b"], "one.csv", { type: "text/csv" })
  expect(mergeSharedText(draft, "caption", [], Array(8).fill(file))).toContain("9")
  expect(mergeSharedText(draft, "caption", [], [{ size: 400 * 1024 * 1024 } as File])).toContain("400")
  expect(draft.text).toBe("prior")
  expect(draft.files).toEqual([old])
  expect(mergeSharedText(draft, "caption", [], [file])).toBe("")
  expect(draft.text).toBe("prior\n\ncaption")
  expect(draft.quote).toBe("citation")
  expect(draft.files).toEqual([old, { file }])
  expect(draft.images).toHaveLength(1)
})

it("preserves shared UTF-8 document bytes and stages in 1 MiB chunks only on send", async () => {
  const MiB = 1024 * 1024
  const raw = "\xef\xbb\xbf" + "a".repeat(MiB - 3) + "\r\n"
  const size = 3 << 17
  for (let i = 0; i < raw.length; i += size) {
    readAttachment.mockResolvedValueOnce({
      name: "note.txt",
      mediaType: "text/plain",
      data: btoa(raw.slice(i, i + size)),
      end: i + size >= raw.length,
    })
  }
  const [doc] = await readSharedDocuments("documents:a", 1, () => true)
  expect(doc.text).toBe(raw.slice(3))
  const draft = new Draft()
  expect(mergeSharedText(draft, "caption", [], [doc.file])).toBe("")
  expect(api.stagePromptFile).not.toHaveBeenCalled()
  expect(api.sendWithFiles).not.toHaveBeenCalled()
  api.stagePromptFile.mockResolvedValueOnce("").mockResolvedValueOnce("receipt")
  await sendFiles("a", "session", draft.text, "id", draft.images, draft.files)
  const [first, last] = api.stagePromptFile.mock.calls
  expect(first[2]).toMatchObject({ name: "note.txt", size: raw.length, offset: 0 })
  expect(last[2].offset).toBe(MiB)
  expect(atob(first[2].data) + atob(last[2].data)).toBe(raw)
  expect(api.sendWithFiles).toHaveBeenCalledExactlyOnceWith("a", "session", "caption", "id", [], ["receipt"])
})
