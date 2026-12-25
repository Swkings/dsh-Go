// @vitest-environment jsdom
import { afterEach, beforeAll, expect, test, vi } from "vitest"
import type { Message } from "./api"
import { closeAttachment, renderAttachments } from "./attachment"
import { ChatHistory } from "./chatHistory"

const read = vi.hoisted(() => vi.fn())
vi.mock("./api", () => ({ api: { previewAttachment: read } }))

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
afterEach(() => {
  closeAttachment()
  document.body.replaceChildren()
  read.mockReset()
})

function fixture(scope = "active") {
  const parent = document.createElement("article")
  document.body.append(parent)
  const msg: Message = {
    role: "user",
    text: "",
    seq: 12,
    attachments: [
      { kind: "file", attachmentId: "f", name: "C:\\private\\notes.txt" },
      { kind: "image", attachmentId: "a", name: "token=hidden", width: 4, height: 8, offloaded: true },
      { kind: "image", attachmentId: "", name: "https://example.invalid/private.png" },
    ],
  }
  renderAttachments(parent, "session", scope, msg)
  return parent
}

test("history exposes masked labels and resolves only the explicitly selected image", async () => {
  const parent = fixture()
  expect(read).not.toHaveBeenCalled()
  expect(parent.querySelectorAll("button")).toHaveLength(1)
  expect(parent.querySelector("a,img")).toBeNull()
  expect(parent.innerHTML).not.toMatch(/token=hidden|private|https:/)
  expect(parent.textContent).toContain("token=••••••")
  expect(parent.textContent).toContain("4 × 8")
  expect(parent.textContent).toContain("占位符")
  read.mockResolvedValue({ name: "ignored", mediaType: "image/png", data: "AA==" })
  parent.querySelector("button")!.click()
  await vi.waitFor(() => expect(document.querySelector("dialog img")).not.toBeNull())
  expect(read).toHaveBeenCalledExactlyOnceWith("session", "active", 12, 1)
  const image = document.querySelector("dialog img")!
  expect(image.getAttribute("src")).toBe("data:image/png;base64,AA==")
  const zoom = image.closest("button")!
  zoom.click()
  expect(zoom.getAttribute("aria-pressed")).toBe("true")
  image.dispatchEvent(new Event("error"))
  expect(document.querySelector("dialog img")).toBeNull()
  expect(document.querySelector("dialog")?.textContent).toContain("无法读取")
  closeAttachment()
  expect(document.querySelector("dialog")).toBeNull()
})

test("switching chats cancels a pending preview and never paints late bytes", async () => {
  const parent = fixture()
  let release!: (value: unknown) => void
  const pending = new Promise(resolve => (release = resolve))
  const cancel = vi.fn()
  read.mockReturnValue(Object.assign(pending, { cancel }))
  parent.querySelector("button")!.click()
  const stage = document.querySelector(".attachment-stage")!
  closeAttachment()
  expect(cancel).toHaveBeenCalledOnce()
  expect(fixture("").querySelector("button")).toBeNull()
  release({ mediaType: "image/png", data: "AA==" })
  await pending
  expect(document.querySelector("dialog")).toBeNull()
  expect(stage.querySelector("img")).toBeNull()
})

test("a reconnected chat reuses neither the open preview nor the previous snapshot scope", async () => {
  const history = new ChatHistory(
    document.createElement("div"),
    document.createElement("button"),
    vi.fn(),
    vi.fn(),
  )
  document.body.append(history.root)
  history.clear("s")
  const tool = { role: "tool", text: "", seq: 3, attachments: [{ kind: "image", attachmentId: "same" }] }
  read.mockResolvedValue({ mediaType: "image/png", data: "AA==" })
  for (const scope of ["old", "fresh"]) {
    history.snapshot({ type: "snapshot", sessionId: "s", scope, messages: [tool] })
    history.root.querySelector<HTMLButtonElement>("details button.message-attachment")!.click()
    await vi.waitFor(() => expect(document.querySelector("dialog img")).not.toBeNull())
    expect(read).toHaveBeenLastCalledWith("s", scope, 3, 0)
    if (scope === "old") history.suspend()
    else history.clear("different")
    expect(document.querySelector("dialog")).toBeNull()
  }
})

test("non-raster payloads and host errors are not embedded in the WebView", async () => {
  const parent = fixture()
  read
    .mockResolvedValueOnce({ mediaType: "image/svg+xml", data: "private" })
    .mockRejectedValueOnce(new Error("private"))
  for (let n = 0; n < 2; n++) {
    parent.querySelector("button")!.click()
    await vi.waitFor(() => expect(document.querySelector("dialog .problem")).not.toBeNull())
    expect(document.querySelector("dialog img")).toBeNull()
    expect(document.body.innerHTML).not.toContain("private")
    closeAttachment()
  }
  expect(read).toHaveBeenCalledTimes(2)
})
