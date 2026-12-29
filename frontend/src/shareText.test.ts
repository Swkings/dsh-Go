// @vitest-environment jsdom
import { expect, it, vi } from "vitest"
import { Draft } from "./composer"
import { mergeSharedText } from "./shareText"

vi.mock("./api", () => ({ api: {} }))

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
