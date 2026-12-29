// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { watchReplayOpen } from "./replayOpen"

const api = vi.hoisted(() => ({ pendingReplay: vi.fn(), resolveReplay: vi.fn(), openHosted: vi.fn() }))
const service = vi.hoisted(() => ({
  PreviewOpenedProfile: vi.fn(),
  ReadSharedAttachment: vi.fn(),
  DiscardSharedAttachments: vi.fn(),
  ApplyProfile: vi.fn(),
  DiscardOpenedProfile: vi.fn(),
}))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
const on = vi.hoisted(() => vi.fn())
vi.mock("./api", () => ({ api }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: on }, System: { IsMobile: () => true } }))

const append = vi.fn()
let show: () => void
let owner: { host: string; generation: number } | undefined
const target = () => owner
const wake = () => on.mock.calls[0][1]()
const prompt = () => document.querySelector<HTMLDialogElement>("dialog[open]")!
const submit = () => prompt().querySelector<HTMLButtonElement>("button.primary")!
const replay = {
  title: "Preview",
  entries: [
    { type: "command", t: 0, line: "example command" },
    { type: "reply", t: 1, text: "[link](https://example.invalid/) ![](https://example.invalid/file)" },
  ],
}

beforeEach(() => {
  vi.resetAllMocks()
  owner = undefined
  service.DiscardOpenedProfile.mockResolvedValue(undefined)
  service.DiscardSharedAttachments.mockResolvedValue(undefined)
  Object.defineProperty(document, "hidden", { value: false, configurable: true })
  document.body.innerHTML = '<div id="notice"></div><textarea>draft</textarea>'
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  api.pendingReplay.mockResolvedValue("first")
  api.resolveReplay.mockResolvedValue(null)
})

afterEach(() => {
  document.removeEventListener("visibilitychange", show)
  expect(api.openHosted).not.toHaveBeenCalled()
  expect(document.querySelector("textarea")!.value).toBe("draft")
})

it("confirms a cold file open once and renders locally with no external targets", async () => {
  api.resolveReplay.mockResolvedValue({ replay })
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(prompt()?.textContent).toContain("不会上传文件"))
  expect(on.mock.calls[0][0]).toBe("mobile:replay")
  expect(api.resolveReplay).not.toHaveBeenCalled()
  const open = submit()
  open.click()
  open.click()
  await vi.waitFor(() => expect(prompt()?.textContent).toContain("example command"))
  expect(api.resolveReplay.mock.calls).toEqual([["first", true]])
  expect(prompt().querySelector("a, img, script")).toBeNull()
  prompt().close()
  expect(api.resolveReplay).toHaveBeenCalledOnce()
})

it("waits for a preceding dialog and host switch, and discards a declined hot offer", async () => {
  let busy = true
  const editor = document.createElement("dialog")
  document.body.append(editor)
  editor.showModal()
  show = watchReplayOpen(() => busy, target, append)
  api.pendingReplay.mockResolvedValue("second")
  await wake()
  busy = false
  show()
  expect(prompt()).toBe(editor)
  expect(api.resolveReplay).not.toHaveBeenCalled()
  editor.close()
  await vi.waitFor(() => expect(submit()).toBeTruthy())
  prompt().querySelector<HTMLButtonElement>("section button")!.click()
  expect(api.resolveReplay.mock.calls).toEqual([["second", false]])
})

it("never substitutes a newer document into an earlier confirmation", async () => {
  let finish!: (value: { replay: typeof replay }) => void
  const waiting = new Promise<{ replay: typeof replay }>(resolve => {
    finish = resolve
  })
  api.resolveReplay.mockReturnValueOnce(waiting)
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(submit()).toBeTruthy())
  submit().click()
  api.pendingReplay.mockResolvedValue("replacement")
  await wake()
  finish({ replay })
  await waiting
  expect(prompt().textContent).not.toContain("Preview")
  expect(submit()).toBeTruthy()
  expect(api.resolveReplay).toHaveBeenCalledOnce()
  api.pendingReplay.mockResolvedValue("")
  await wake()
  expect(prompt()).toBeNull()
  expect(api.resolveReplay.mock.calls[1]).toEqual(["replacement", false])
})

it("rejects an unsupported document without exposing an untrusted error", async () => {
  api.resolveReplay.mockRejectedValue(new Error("share/kind untrusted detail"))
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(submit()).toBeTruthy())
  submit().click()
  await vi.waitFor(() => expect(prompt()?.textContent).toContain("请选择有效的"))
  expect(prompt().textContent).not.toContain("untrusted")
})

it("does not queue a profile opened offline to preview after connecting", async () => {
  api.resolveReplay.mockRejectedValue(new Error("dsh/disconnected"))
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(submit()).toBeTruthy())
  submit().click()
  await vi.waitFor(() => expect(prompt()?.textContent).toContain("请连接目标主机后重新打开"))
  owner = { host: "Test host", generation: 1 }
  show()
  expect(service.PreviewOpenedProfile).not.toHaveBeenCalled()
  expect(service.ApplyProfile).not.toHaveBeenCalled()
})

async function reviewSettings() {
  owner = { host: "Test host", generation: 1 }
  api.resolveReplay.mockResolvedValue({ profile: true })
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(submit()).toBeTruthy())
  submit().click()
  await vi.waitFor(() => expect(prompt().textContent).toContain("Test host"))
  expect(prompt().querySelector("textarea, input[type=file]")).toBeNull()
  expect(service.PreviewOpenedProfile).not.toHaveBeenCalled()
  service.PreviewOpenedProfile.mockResolvedValue({
    id: "review",
    changes: [
      { id: "theme", namespace: "ui-theme", path: ["preference"], current: "light", value: "dark" },
      { id: "limit", namespace: "ui-workspace", path: ["recentViewLimit"], current: 8, value: 16 },
    ],
  })
  prompt().querySelector<HTMLButtonElement>(".tool-row button")!.click()
  await vi.waitFor(() => expect(prompt().textContent).toContain("light → dark"))
  expect(service.PreviewOpenedProfile.mock.calls).toEqual([["first"]])
  expect(submit().disabled).toBe(true)
  prompt().querySelector<HTMLInputElement>("input[type=checkbox]")!.click()
  expect(service.ApplyProfile).not.toHaveBeenCalled()
  return submit()
}

it("requires an explicit preview, selection and confirmation on the displayed host", async () => {
  const apply = await reviewSettings()
  service.ApplyProfile.mockResolvedValue([{ namespace: "ui-theme", count: 1, status: "applied" }])
  apply.click()
  apply.click()
  await vi.waitFor(() => expect(prompt().textContent).toContain("写入后已核对"))
  expect(service.ApplyProfile.mock.calls).toEqual([["review", ["theme"]]])
  prompt().close()
  expect(service.DiscardOpenedProfile.mock.calls).toEqual([["first"]])
})

it.each(["close", "replace", "reconnect"])("invalidates the previous profile on %s", async reason => {
  const stale = await reviewSettings()
  if (reason === "close") prompt().close()
  if (reason === "replace") {
    api.pendingReplay.mockResolvedValue("replacement")
    await wake()
    expect(prompt()?.textContent).toContain("在本机读取此文件")
  }
  if (reason === "reconnect") {
    owner = { host: "Test host", generation: 2 }
    show()
    expect(prompt()).toBeNull()
  }
  stale.click()
  expect(service.ApplyProfile).not.toHaveBeenCalled()
  expect(service.DiscardOpenedProfile.mock.calls).toEqual([["first"]])
})

it("discards a profile that resolves after closing its file prompt", async () => {
  owner = { host: "Test host", generation: 1 }
  let finish!: (value: { profile: boolean }) => void
  const waiting = new Promise<{ profile: boolean }>(resolve => {
    finish = resolve
  })
  api.resolveReplay.mockReturnValueOnce(waiting)
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(submit()).toBeTruthy())
  submit().click()
  prompt().close()
  finish({ profile: true })
  await vi.waitFor(() => expect(service.DiscardOpenedProfile.mock.calls).toEqual([["first"]]))
  expect(prompt()).toBeNull()
  expect(service.PreviewOpenedProfile).not.toHaveBeenCalled()
})

it.each(["text", "mixed"])("dismisses unopened iOS %s without reading it", async kind => {
  const ticket = kind + ":ios-first"
  api.pendingReplay.mockResolvedValue(ticket)
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(submit()).toBeTruthy())
  prompt().close()
  expect(api.resolveReplay).not.toHaveBeenCalled()
  expect(service.DiscardSharedAttachments.mock.calls).toEqual([[ticket]])
  expect(append).not.toHaveBeenCalled()
})

it("leaves the iOS queue on hold until the deferred review is actually closed", async () => {
  const ticket = "text:ios-first"
  api.pendingReplay.mockResolvedValue(ticket)
  api.resolveReplay.mockResolvedValue({ text: "First" })
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(submit().textContent).toBe("连接后再预览"))
  submit().click()
  expect(service.DiscardSharedAttachments).not.toHaveBeenCalled()
  expect(api.resolveReplay).not.toHaveBeenCalled()
  owner = { host: "Target", generation: 2 }
  show()
  submit().click()
  await vi.waitFor(() => expect(prompt()?.querySelector("textarea")?.value).toBe("First"))
  expect(service.DiscardSharedAttachments).not.toHaveBeenCalled()
  prompt().close()
  expect(service.DiscardSharedAttachments.mock.calls).toEqual([[ticket]])
  api.pendingReplay.mockResolvedValue("photos:ios-next")
  await wake()
  expect(submit().textContent).toBe("预览图片")
  expect(api.resolveReplay.mock.calls).toEqual([[ticket, true]])
  expect(append).not.toHaveBeenCalled()
})

it("postpones a shared text until manual connection and asks separately before appending it", async () => {
  const text = "<img src=x>\n/command\nhttps://example.invalid/"
  api.pendingReplay.mockResolvedValue("text:first")
  api.resolveReplay.mockResolvedValue({ text })
  append.mockResolvedValue("")
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(submit().textContent).toBe("连接后再预览"))
  submit().click()
  show()
  expect(prompt()).toBeNull()
  expect(api.resolveReplay).not.toHaveBeenCalled()
  owner = { host: "Target", generation: 2 }
  show()
  expect(submit().textContent).toBe("预览文字")
  submit().click()
  await vi.waitFor(() => expect(prompt().querySelector("textarea")?.value).toBe(text))
  expect(prompt().querySelector("textarea")?.readOnly).toBe(true)
  expect(prompt().textContent).toContain("Target")
  expect(prompt().querySelector("img, a, script")).toBeNull()
  expect(api.resolveReplay.mock.calls).toEqual([["text:first", true]])
  expect(append).not.toHaveBeenCalled()
  const confirm = submit()
  confirm.click()
  confirm.click()
  await vi.waitFor(() => expect(prompt()).toBeNull())
  expect(append.mock.calls).toEqual([[text, expect.any(Function)]])
})

it.each(["close", "replace", "disconnect", "pause"])("never appends a stale preview after %s", async reason => {
  owner = { host: "Host", generation: 1 }
  api.pendingReplay.mockResolvedValue("text:first")
  api.resolveReplay.mockResolvedValue({ text: "long".repeat(5001) })
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(submit()).toBeTruthy())
  submit().click()
  await vi.waitFor(() => expect(prompt().textContent).toContain(".txt"))
  const stale = submit()
  if (reason === "replace" || reason === "pause") {
    api.pendingReplay.mockResolvedValue(reason === "replace" ? "file" : "")
    await wake()
  } else if (reason === "close") prompt().close()
  else {
    owner = undefined
    show()
  }
  stale.click()
  expect(append).not.toHaveBeenCalled()
  expect(prompt()?.querySelector("textarea")).toBeFalsy()
})

it("does not show private Android text or accept a stale deferred offer", async () => {
  api.pendingReplay.mockResolvedValue("text:before")
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(submit()).toBeTruthy())
  submit().click()
  api.pendingReplay.mockResolvedValue("")
  await wake()
  owner = { host: "Target", generation: 2 }
  show()
  expect(prompt()).toBeNull()
  api.pendingReplay.mockResolvedValue("text:after")
  await wake()
  api.resolveReplay.mockRejectedValue(new Error("share/private"))
  submit().click()
  await vi.waitFor(() => expect(prompt().textContent).toContain("凭据或私密链接"))
  expect(api.resolveReplay.mock.calls).toEqual([["text:after", true]])
  expect(append).not.toHaveBeenCalled()
})

async function photoOffer(count = 2, text = "") {
  owner = { host: "Target", generation: 1 }
  api.pendingReplay.mockResolvedValue("photos:a")
  api.resolveReplay.mockResolvedValue({ photoCount: count, text })
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(submit().textContent).toBe("预览图片"))
  expect(service.ReadSharedAttachment).not.toHaveBeenCalled()
  expect(api.resolveReplay).not.toHaveBeenCalled()
}

it("reads photos only after acceptance and merges only selected pictures after review", async () => {
  await photoOffer(2, "caption")
  service.ReadSharedAttachment.mockResolvedValueOnce({ mediaType: "image/png", data: "iVBO", end: false })
    .mockResolvedValueOnce({ mediaType: "image/png", data: "Rw==", end: true })
    .mockResolvedValueOnce({ mediaType: "image/jpeg", data: "/9j/", end: true })
  append.mockResolvedValue("")
  submit().click()
  await vi.waitFor(() => expect(prompt().querySelectorAll("img")).toHaveLength(2))
  expect(prompt().querySelector("img")?.src).toBe("data:image/png;base64,iVBORw==")
  expect(prompt().querySelector("textarea")?.value).toBe("caption")
  expect(service.ReadSharedAttachment.mock.calls).toEqual([["photos:a"], ["photos:a"], ["photos:a"]])
  expect(append).not.toHaveBeenCalled()
  const first = prompt().querySelector<HTMLInputElement>("input")!
  first.click()
  submit().click()
  expect(first.disabled).toBe(true)
  first.click()
  submit().click()
  await vi.waitFor(() => expect(prompt()).toBeNull())
  expect(append.mock.calls).toEqual([
    ["caption", expect.any(Function), [{ mediaType: "image/jpeg", name: "image-2.jpg", data: "/9j/" }]],
  ])
  expect(service.DiscardSharedAttachments.mock.calls).toEqual([["photos:a"]])
})

it("requires a photo when no caption was shared and never appends a partial load", async () => {
  await photoOffer(1)
  service.ReadSharedAttachment.mockResolvedValueOnce({ mediaType: "image/jpeg", data: "/9j/", end: true })
  submit().click()
  await vi.waitFor(() => expect(prompt().querySelector("img")).toBeTruthy())
  prompt().querySelector<HTMLInputElement>("input")!.click()
  expect(submit().disabled).toBe(true)
  prompt().close()
  api.pendingReplay.mockResolvedValue("photos:b")
  api.resolveReplay.mockResolvedValue({ photoCount: 2 })
  await wake()
  service.ReadSharedAttachment.mockResolvedValueOnce({
    mediaType: "image/jpeg",
    data: "/9j/",
    end: true,
  }).mockRejectedValueOnce(new Error("untrusted"))
  submit().click()
  await vi.waitFor(() => expect(prompt().textContent).toContain("图片读取失败"))
  expect(prompt().textContent).not.toContain("untrusted")
  expect(prompt().querySelector("img, button.primary")).toBeNull()
  expect(append).not.toHaveBeenCalled()
})

it.each(["cancel", "switch", "replace"].flatMap(reason => ["photos", "documents"].map(kind => [kind, reason])))(
  "stops reading %s on %s",
  async (kind, reason) => {
    const photos = kind === "photos"
    const id = kind + ":a"
    owner = { host: "Target", generation: 1 }
    api.pendingReplay.mockResolvedValue(id)
    api.resolveReplay.mockResolvedValue(photos ? { photoCount: 1 } : { documentCount: 1 })
    show = watchReplayOpen(() => false, target, append)
    await vi.waitFor(() => expect(submit()).toBeTruthy())
    let finish!: () => void
    const reading = new Promise(resolve => {
      finish = () =>
        resolve(
          photos
            ? { mediaType: "image/jpeg", data: "/9j/", end: false }
            : { name: "late.txt", mediaType: "text/plain", data: btoa("partial"), end: false },
        )
    })
    service.ReadSharedAttachment.mockReturnValueOnce(reading)
    submit().click()
    await vi.waitFor(() => expect(service.ReadSharedAttachment).toHaveBeenCalledOnce())
    if (reason === "cancel") prompt().close()
    if (reason === "switch") {
      owner = { host: "Target", generation: 2 }
      show()
    }
    if (reason === "replace") {
      api.pendingReplay.mockResolvedValue("text:next")
      await wake()
    }
    expect(service.DiscardSharedAttachments.mock.calls).toEqual([[id]])
    finish()
    await reading
    expect(service.ReadSharedAttachment).toHaveBeenCalledOnce()
    expect(append).not.toHaveBeenCalled()
    expect(prompt()?.querySelector("img, details")).toBeFalsy()
  },
)

it("previews inert documents after consent, adding only checked files with the caption", async () => {
  api.pendingReplay.mockResolvedValue("documents:a")
  api.resolveReplay.mockResolvedValue({ documentCount: 2, text: "caption" })
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(submit().textContent).toBe("连接后再预览"))
  submit().click()
  expect(api.resolveReplay).not.toHaveBeenCalled()
  owner = { host: "Target", generation: 1 }
  show()
  await vi.waitFor(() => expect(submit().textContent).toBe("预览文档"))
  expect(prompt().textContent).toContain("4 MiB")
  expect(service.ReadSharedAttachment).not.toHaveBeenCalled()
  const source = { name: "one.md", mediaType: "text/markdown" }
  const inert = "<a href='https://example.invalid/'>Click</a>"
  service.ReadSharedAttachment.mockResolvedValueOnce({ ...source, data: btoa(inert + "\xe4"), end: false })
    .mockResolvedValueOnce({ ...source, data: btoa("\xbd\xa0"), end: true })
    .mockResolvedValueOnce({ name: "two.csv", mediaType: "text/csv", data: btoa("a,b"), end: true })
  append.mockResolvedValue("")
  submit().click()
  await vi.waitFor(() => expect(prompt().querySelectorAll("details")).toHaveLength(2))
  const details = prompt().querySelector("details")!
  details.open = true
  await vi.waitFor(() => expect(details.querySelector("textarea")?.value).toBe(inert + "你"))
  expect(prompt().querySelector("a,img,script")).toBeNull()
  expect(submit().disabled).toBe(true)
  const second = prompt().querySelectorAll<HTMLInputElement>("input")[1]
  second.click()
  expect(append).not.toHaveBeenCalled()
  submit().click()
  expect(second.disabled).toBe(true)
  await vi.waitFor(() => expect(prompt()).toBeNull())
  expect(append.mock.calls).toEqual([
    [
      "caption",
      expect.any(Function),
      [],
      [expect.objectContaining({ name: "two.csv", type: "text/csv", size: 3 })],
    ],
  ])
  expect(service.DiscardSharedAttachments.mock.calls).toEqual([["documents:a"]])
})

it("discards the entire document preview on a rejected second item", async () => {
  owner = { host: "Target", generation: 1 }
  api.pendingReplay.mockResolvedValue("documents:bad")
  api.resolveReplay.mockResolvedValue({ documentCount: 2, text: "caption" })
  service.ReadSharedAttachment.mockResolvedValueOnce({
    name: "first.txt",
    mediaType: "text/plain",
    data: btoa("ok"),
    end: true,
  }).mockRejectedValueOnce(new Error("share/too-large"))
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(submit()).toBeTruthy())
  submit().click()
  await vi.waitFor(() => expect(prompt().textContent).toContain("附件合计最大 400 MiB"))
  expect(prompt().querySelector("textarea, input, button.primary")).toBeNull()
  prompt().close()
  expect(append).not.toHaveBeenCalled()
  expect(service.DiscardSharedAttachments.mock.calls).toEqual([["documents:bad"]])
})

it("shows large files by name and size, without treating contents as text or an external target", async () => {
  owner = { host: "Target", generation: 3 }
  api.pendingReplay.mockResolvedValue("documents:large")
  api.resolveReplay.mockResolvedValue({ documentCount: 1 })
  service.ReadSharedAttachment.mockResolvedValueOnce({
    handle: "opaque",
    name: "slides.pptx",
    size: 200 << 20,
    mediaType: "application/octet-stream",
    data: "",
    end: true,
  })
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(submit().textContent).toBe("预览文档"))
  expect(prompt().textContent).toContain("200 MiB")
  expect(prompt().textContent).toContain("400 MiB")
  submit().click()
  await vi.waitFor(() => expect(prompt().textContent).toContain("30 MiB"))
  expect(prompt().textContent).toContain("slides.pptx")
  expect(prompt().textContent).toContain("未预览")
  expect(prompt().textContent).not.toContain("opaque")
  expect(prompt().querySelector("a, img, iframe, script, textarea")).toBeNull()
  expect(submit().disabled).toBe(true)
  prompt().querySelector<HTMLInputElement>("input")!.click()
  expect(submit().disabled).toBe(false)
  prompt().close()
  expect(append).not.toHaveBeenCalled()
  expect(service.DiscardSharedAttachments.mock.calls).toEqual([["documents:large"]])
})

it("requires explicit mixed selection, reading photos and documents on the same ticket", async () => {
  owner = { host: "Target", generation: 1 }
  api.pendingReplay.mockResolvedValue("mixed:one")
  api.resolveReplay.mockResolvedValue({ photoCount: 2, documentCount: 2, text: "caption" })
  service.ReadSharedAttachment.mockResolvedValueOnce({ mediaType: "image/png", data: "iVBORw==", end: true })
    .mockResolvedValueOnce({ mediaType: "image/jpeg", data: "/9j/", end: true })
    .mockResolvedValueOnce({ mediaType: "text/plain", data: btoa("note"), name: "sample.txt", end: true })
    .mockResolvedValueOnce({
      mediaType: "application/pdf",
      data: "",
      name: "sample.pdf",
      size: 10240,
      handle: "opaque",
      end: true,
    })
  append.mockResolvedValue("")
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(submit().textContent).toBe("预览附件"))
  expect(service.ReadSharedAttachment).not.toHaveBeenCalled()
  submit().click()
  await vi.waitFor(() => expect(prompt().querySelectorAll("input")).toHaveLength(4))
  expect(api.resolveReplay.mock.calls).toEqual([["mixed:one", true]])
  expect(service.ReadSharedAttachment.mock.calls).toEqual(Array(4).fill(["mixed:one"]))
  const checks = Array.from(prompt().querySelectorAll("input"))
  expect(checks.some(item => item.checked)).toBe(false)
  expect(submit().disabled).toBe(true)
  checks[1].click()
  expect(submit().disabled).toBe(false)
  checks[3].click()
  checks[1].click()
  expect(submit().disabled).toBe(false)
  checks[3].click()
  expect(submit().disabled).toBe(true)
  checks[1].click()
  checks[3].click()
  expect(append).not.toHaveBeenCalled()
  submit().click()
  await vi.waitFor(() => expect(prompt()).toBeNull())
  expect(append.mock.calls).toEqual([
    [
      "caption",
      expect.any(Function),
      [{ mediaType: "image/jpeg", name: "image-2.jpg", data: "/9j/" }],
      [{ name: "sample.pdf", type: "application/pdf", size: 10240, handle: "opaque" }],
    ],
  ])
  expect(service.DiscardSharedAttachments.mock.calls).toEqual([["mixed:one"]])
})

it("does not expose a partial mixed batch after a document permission failure", async () => {
  owner = { host: "Target", generation: 1 }
  api.pendingReplay.mockResolvedValue("mixed:bad")
  api.resolveReplay.mockResolvedValue({ photoCount: 1, documentCount: 1, text: "caption" })
  service.ReadSharedAttachment.mockResolvedValueOnce({
    mediaType: "image/png",
    data: "iVBORw==",
    end: true,
  }).mockRejectedValueOnce(new Error("untrusted details"))
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(submit()).toBeTruthy())
  submit().click()
  await vi.waitFor(() => expect(prompt().textContent).toContain("检查附件访问权限"))
  expect(prompt().textContent).not.toContain("untrusted")
  expect(prompt().querySelector("img,input,textarea,button.primary")).toBeNull()
  prompt().close()
  expect(append).not.toHaveBeenCalled()
  expect(service.DiscardSharedAttachments.mock.calls).toEqual([["mixed:bad"]])
})

it("abandons pending MIME checks when the host switches before the first mixed receipt", async () => {
  owner = { host: "Target", generation: 1 }
  api.pendingReplay.mockResolvedValue("mixed:pending")
  let finish!: () => void
  const receipt = new Promise(resolve => {
    finish = () => resolve({ photoCount: 1, documentCount: 1 })
  })
  api.resolveReplay.mockReturnValueOnce(receipt)
  show = watchReplayOpen(() => false, target, append)
  await vi.waitFor(() => expect(submit().textContent).toBe("预览附件"))
  submit().click()
  owner = { host: "Target", generation: 2 }
  show()
  expect(prompt()).toBeNull()
  expect(service.DiscardSharedAttachments).toHaveBeenCalledWith("mixed:pending")
  finish()
  await receipt
  expect(service.ReadSharedAttachment).not.toHaveBeenCalled()
  expect(append).not.toHaveBeenCalled()
})
