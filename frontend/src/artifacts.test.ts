// @vitest-environment jsdom
import { afterEach, beforeAll, expect, test, vi } from "vitest"
import { ChatHistory } from "./chatHistory"
import { applyLanguage } from "./i18n"
import type { ChatEvent, Message } from "./api"

const ios = vi.hoisted(() => vi.fn(() => false))
vi.mock("@wailsio/runtime", () => ({ System: { IsIOS: ios } }))
const api = vi.hoisted(() => ({
  history: vi.fn(),
  previewArtifact: vi.fn(),
  downloadArtifact: vi.fn(),
  openArtifact: vi.fn(),
}))
vi.mock("./api", () => ({ api }))

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})

afterEach(async () => {
  document.body.replaceChildren()
  vi.resetAllMocks()
  await applyLanguage("zh")
})

const group = (turn: number, endSeq: number, ...paths: string[]) => ({
  turn,
  endSeq,
  files: paths.map(path => ({ path, origin: "delivered", description: "report " + turn })),
})
const row = (seq: number, role = "assistant"): Message => ({ seq, role, text: "reply " + seq })
function historyOf(extra: Partial<ChatEvent> = {}) {
  const history = new ChatHistory(
    document.createElement("div"),
    document.createElement("button"),
    vi.fn(),
    vi.fn(),
  )
  document.body.append(history.root, history.artifacts.button)
  history.clear("main")
  history.snapshot({
    type: "snapshot",
    sessionId: "main",
    scope: "first",
    messages: [row(4)],
    beforeSeq: 4,
    cursor: 5,
    artifacts: [group(2, 5, "/out/doc.md")],
    ...extra,
  })
  return history
}
const cards = () => [...document.querySelectorAll<HTMLElement>(".artifact-card")]
const find = (selector: string) => document.querySelector<HTMLButtonElement>(selector)!
const stage = () => find(".artifact-stage")
const status = () => find(".artifact-review [role=status]")

test("turn cards follow changes, expand after four and never become chat messages or automatic file reads", () => {
  const edit = { ...row(2, "tool"), fileChange: { path: "a.md", created: true, turn: 1, hunks: [] } }
  const messages = [row(1, "user"), edit, row(3), row(5, "user"), row(6)]
  const history = historyOf({
    messages,
    artifacts: [group(1, 4, "a.md", "b", "c", "d", "e.pdf"), group(2, 7, "a.md")],
  })
  expect(history.messages).toEqual(messages)
  expect(cards()[0].previousElementSibling?.className).toContain("change-card")
  expect(cards()[0].nextElementSibling?.getAttribute("data-seq")).toBe("5")
  expect(cards()[0].querySelectorAll(".artifact-file")).toHaveLength(4)
  find(".artifact-more").click()
  expect(cards()[0].querySelectorAll(".artifact-file")).toHaveLength(5)
  expect(find(".artifact-more").getAttribute("aria-expanded")).toBe("true")
  find(".artifact-more").click()
  expect(find(".artifact-more").getAttribute("aria-expanded")).toBe("false")
  history.artifacts.button.click()
  const list = [...document.querySelectorAll(".artifact-review .artifact-file")]
  expect(list).toHaveLength(6)
  expect(list[0].textContent).toContain("report 2")
  expect(list[1].textContent).toContain("report 1")
  expect(api.previewArtifact).not.toHaveBeenCalled()
  expect(api.downloadArtifact).not.toHaveBeenCalled()
})

test("history and reconnect retain only the prefix and reauthorize actions under the new scope", async () => {
  const history = historyOf({ hasMore: true })
  history.artifacts.button.click()
  expect(find(".artifact-review").textContent).toContain("还有更早的消息未加载")
  find(".artifact-review header button").click()
  api.history.mockResolvedValueOnce({
    messages: [row(1)],
    beforeSeq: 0,
    hasMore: false,
    artifacts: [group(1, 2, "old.txt")],
  })
  find(".older").click()
  await vi.waitFor(() => expect(cards()).toHaveLength(2))
  history.suspend()
  expect(history.artifacts.button.hidden).toBe(true)
  history.snapshot({
    type: "snapshot",
    sessionId: "main",
    scope: "new",
    cursor: 8,
    hasMore: true,
    beforeSeq: 3,
    messages: [row(4)],
    artifacts: [group(2, 7, "replacement.txt")],
  })
  expect(cards()).toHaveLength(2)
  expect(cards()[0].textContent).toContain("old.txt")
  expect(cards()[1].textContent).toContain("replacement.txt")
  expect(document.body.textContent).not.toContain("doc.md")
  api.downloadArtifact.mockResolvedValueOnce(false).mockResolvedValueOnce(true)
  find(".artifact-file").click()
  find(".artifact-save").click()
  await vi.waitFor(() => expect(find(".artifact-save").disabled).toBe(false))
  expect(status().textContent).toBe("")
  find(".artifact-save").click()
  await vi.waitFor(() => expect(status().textContent).toBe("文件已保存"))
  expect(api.downloadArtifact).toHaveBeenCalledWith("main", "new", 2, "old.txt")
  history.clear("other")
  expect(cards()).toHaveLength(0)
  expect(document.querySelector("dialog")).toBeNull()
  expect(history.artifacts.button.hidden).toBe(true)
})

test("preview renders plain text, masks sensitive values and never exposes the raw failure", async () => {
  const group1 = group(1, 5, "/out/<a>.html", "data.zip")
  group1.files[0].description = "<img src=x> token=synthetic"
  historyOf({ artifacts: [group1] })
  find(".artifact-file").click()
  expect(document.querySelector("img,a")).toBeNull()
  expect(document.body.textContent).not.toContain("synthetic")
  expect(api.previewArtifact).not.toHaveBeenCalled()
  api.previewArtifact
    .mockResolvedValueOnce({ text: "<script>alert()</script> token=synthetic", partial: true })
    .mockRejectedValueOnce(new Error("private detail"))
    .mockRejectedValueOnce(new Error("session/artifact-private"))
  find(".artifact-preview").click()
  await vi.waitFor(() => expect(stage().textContent).toContain("<script>"))
  expect(api.previewArtifact).toHaveBeenCalledWith("main", "first", 5, "/out/<a>.html")
  expect(status().textContent).toContain("500")
  expect(stage().querySelector("script")).toBeNull()
  expect(stage().textContent).not.toContain("synthetic")
  find(".artifact-preview").click()
  await vi.waitFor(() => expect(status().textContent).toContain("无法预览"))
  expect(document.body.textContent).not.toContain("private detail")
  expect(stage().textContent).toBe("")
  find(".artifact-preview").click()
  await vi.waitFor(() => expect(status().textContent).toContain("已隐藏预览"))
  find(".artifact-heading button").click()
  find(".artifact-review .artifact-file:last-child").click()
  expect(find(".artifact-preview")).toBeNull()
  expect(find(".artifact-save")).toBeTruthy()
})

test("preview accepts only raster data and cancels pending reads on a new snapshot", async () => {
  const history = historyOf({ artifacts: [group(2, 5, "f.png")] })
  const image = "data:image/png;base64,iVBORw0KGgo="
  const cancel = vi.fn()
  let resolve!: (value: { image: string }) => void
  const late = new Promise<{ image: string }>(finish => (resolve = finish))
  api.previewArtifact
    .mockResolvedValueOnce({ image: "https://example.invalid/" })
    .mockResolvedValueOnce({ image: "data:image/svg+xml;base64,PHN2Zz4=" })
    .mockResolvedValueOnce({ image })
    .mockReturnValueOnce(Object.assign(late, { cancel }))
  find(".artifact-file").click()
  for (let i = 0; i < 2; i++) {
    find(".artifact-preview").click()
    await vi.waitFor(() => expect(status().textContent).toContain("无法预览"))
    expect(document.querySelector("img")).toBeNull()
  }
  find(".artifact-preview").click()
  await vi.waitFor(() => expect(stage().querySelector("img")?.src).toBe(image))
  find(".artifact-preview").click()
  history.snapshot({ type: "snapshot", sessionId: "main", scope: "rotated", messages: [] })
  expect(cancel).toHaveBeenCalledOnce()
  resolve({ image })
  await late
  expect(document.querySelector("img,dialog,.artifact-card")).toBeNull()
  expect(history.artifacts.button.hidden).toBe(true)
})

test("labels and details follow all six languages without confusing inferred links with deliveries", async () => {
  const history = historyOf({
    artifacts: [{ turn: 2, endSeq: 5, files: [{ path: "doc.csv", origin: "linked" }] }],
  })
  const labels = new Set<string>()
  for (const language of ["zh", "en", "es", "ja", "ko", "ru"]) {
    await applyLanguage(language)
    history.relabel()
    expect(cards()[0].textContent).toContain("2")
    find(".artifact-file").click()
    const dialog = find(".artifact-review")
    expect(dialog.getAttribute("aria-label")).toBe(history.artifacts.button.title)
    labels.add(history.artifacts.button.title)
    if (language === "zh") expect(dialog.textContent).toContain("回复中的本地链接")
    else expect(dialog.textContent).not.toMatch(/交付|链接|预览|另存/)
    find(".artifact-review header button").click()
  }
  expect(labels.size).toBe(6)
})

test("iOS system preview and app chooser only run on separate explicit actions", async () => {
  ios.mockReturnValue(true)
  historyOf({ artifacts: [group(2, 5, "/out/Price list.PDF")] })
  find(".artifact-file").click()
  expect(find(".artifact-review").textContent).toContain("系统预览不会遮挡敏感信息")
  expect(api.openArtifact).not.toHaveBeenCalled()
  api.openArtifact
    .mockRejectedValueOnce(new Error("private detail"))
    .mockRejectedValueOnce(new Error("private detail"))
    .mockResolvedValueOnce(undefined)
  find(".artifact-preview").click()
  expect(find(".artifact-open-with").disabled).toBe(true)
  expect(find(".artifact-save").disabled).toBe(true)
  await vi.waitFor(() => expect(status().textContent).toContain("无法预览"))
  expect(api.openArtifact).toHaveBeenCalledExactlyOnceWith("main", "first", 5, "/out/Price list.PDF", false)
  find(".artifact-open-with").click()
  await vi.waitFor(() => expect(status().textContent).toContain("无法用其他应用打开"))
  expect(document.body.textContent).not.toContain("private detail")
  expect(api.openArtifact).toHaveBeenLastCalledWith("main", "first", 5, "/out/Price list.PDF", true)
  find(".artifact-open-with").click()
  await vi.waitFor(() => expect(status().textContent).toBe(""))
  expect(api.previewArtifact).not.toHaveBeenCalled()
  expect(api.downloadArtifact).not.toHaveBeenCalled()
  expect(document.querySelector("a,iframe,object,embed")).toBeNull()
})

test("system actions are limited to iOS PDF and Office files and cancelled on a scope change", async () => {
  const history = historyOf({ artifacts: [group(2, 5, "quote.docx", "active.html", "archive.zip", "slides.ppt")] })
  find(".artifact-file").click()
  expect(document.querySelector(".artifact-preview,.artifact-open-with")).toBeNull()
  find(".artifact-review header button").click()
  ios.mockReturnValue(true)
  const files = document.querySelectorAll<HTMLButtonElement>(".artifact-file")
  for (const index of [1, 2]) {
    files[index].click()
    expect(document.querySelector(".artifact-open-with")).toBeNull()
    find(".artifact-review header button").click()
  }
  const cancel = vi.fn()
  let resolve!: () => void
  const deferred = new Promise<void>(finish => (resolve = finish))
  api.openArtifact.mockReturnValueOnce(Object.assign(deferred, { cancel }))
  files[3].click()
  find(".artifact-open-with").click()
  history.snapshot({ type: "snapshot", sessionId: "main", scope: "rotated", messages: [] })
  expect(cancel).toHaveBeenCalledOnce()
  resolve()
  await deferred
  expect(document.querySelector("dialog")).toBeNull()
})

test("all six languages identify the iOS system actions and disclose original file access", async () => {
  ios.mockReturnValue(true)
  const history = historyOf({ artifacts: [group(2, 5, "book.xlsx")] })
  const labels = [".artifact-preview", ".artifact-open-with", ".artifact-body > small"]
  const seen = labels.map(() => new Set<string>())
  for (const language of ["zh", "en", "es", "ja", "ko", "ru"]) {
    await applyLanguage(language)
    history.relabel()
    find(".artifact-file").click()
    labels.forEach((selector, i) => seen[i].add(find(selector).textContent))
    find(".artifact-review header button").click()
  }
  for (const translations of seen) expect(translations.size).toBe(6)
})
