// @vitest-environment jsdom
import { afterEach, beforeAll, expect, test, vi } from "vitest"
import type { Message } from "./api"
import { ChatHistory } from "./chatHistory"
import { conversationText } from "./exportContent"
import { replayReview } from "./replayReview"
import { applyLanguage } from "./i18n"

const api = vi.hoisted(() => ({ history: vi.fn() }))
vi.mock("./api", () => ({ api }))
const writeText = vi.fn()
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true })
})
afterEach(async () => {
  document.body.replaceChildren()
  vi.resetAllMocks()
  await applyLanguage("zh")
})

function historyOf(messages: Message[], running = false, hasMore = false) {
  const history = new ChatHistory(
    document.createElement("div"),
    document.createElement("button"),
    vi.fn(),
    vi.fn(),
  )
  document.body.append(history.root)
  history.clear("session")
  history.snapshot({
    type: "snapshot",
    sessionId: "session",
    scope: "connection",
    messages,
    running,
    hasMore,
    beforeSeq: messages[0]?.seq,
  })
  return history
}

const user = (seq: number): Message => ({ role: "user", text: "test", seq })
function edit(seq: number, path: string, lines: string[], created = false, turn = 1): Message {
  return {
    role: "tool",
    text: "ok",
    seq,
    fileChange: { path, created, turn, hunks: [{ lines, newStart: created ? 1 : undefined }] },
  }
}
const cards = () => [...document.querySelectorAll<HTMLButtonElement>(".change-card")]
function find<T extends HTMLElement = HTMLElement>(selector: string) {
  return document.querySelector<T>(selector)!
}
const patch = () => find(".change-patch").textContent
const copy = () => find<HTMLButtonElement>(".change-review .actions button")
const session = () => find<HTMLButtonElement>(".change-scopes button:nth-child(2)").click()

test("completed turns group edits in first-seen order, while streaming or failed edits never create cards", () => {
  const data = edit(4, "./lib/login.dart", ["-old", "+new"])
  const history = historyOf(
    [
      user(1),
      edit(2, "/root/workspace/README.md", ["+a", "+b"], true),
      { ...data, seq: 3, toolStart: true },
      data,
      edit(5, "././lib/login.dart", ["-new", "+done"]),
      { role: "assistant", text: "done", seq: 6 },
      user(7),
      { ...data, seq: 8, toolFailed: true },
      edit(9, "README.md", ["+later"], false, 2),
    ],
    true,
  )
  expect(cards()).toHaveLength(1)
  expect(cards()[0].previousElementSibling?.getAttribute("data-seq")).toBe("6")
  expect(cards()[0].textContent).toContain("2 个文件+4−2")
  history.changes.setRunning(false)
  expect(cards()).toHaveLength(2)
  expect(cards()[1].textContent).toContain("1 个文件+1−0")
  cards()[0].click()
  const select = find<HTMLSelectElement>(".change-review select")
  expect([...select.options].map(o => o.text)).toEqual(["README.md", "lib/login.dart"])
  expect(patch()).toBe("--- /dev/null\n+++ b/README.md\n@@ -0,0 +1,2 @@\n+a\n+b\n")
  expect(writeText).not.toHaveBeenCalled()
  session()
  expect(find(".change-info").textContent).toContain("最近修改 · 第 2 轮")
  expect(patch()).toContain("+b\n@@ -0,0 +1,1 @@\n+later\n")
  select.selectedIndex = 1
  select.dispatchEvent(new Event("change"))
  expect(patch()).toBe(
    "--- a/lib/login.dart\n+++ b/lib/login.dart\n@@ -1,1 +1,1 @@\n-old\n+new\n@@ -1,1 +1,1 @@\n-new\n+done\n",
  )
  expect(find(".change-patch [data-label]").dataset.label).toContain("行号未知")
  expect(find(".change-review").textContent).toContain("未知行号按第 1 行写入补丁。")
  expect(find(".change-patch [data-gutter]").dataset.gutter?.trim()).toBe("")
})

test("only the reviewed patch is copied, with real positional gutters and context on each side", async () => {
  const row = edit(1, "a", [])
  row.fileChange!.hunks = [
    { oldStart: 3, newStart: 3, lines: [" a", "-b", "+B", "+c", " d"] },
    { oldStart: 9, lines: ["-gone"] },
  ]
  const history = historyOf([row])
  cards()[0].click()
  expect(patch()).toBe("--- a/a\n+++ b/a\n@@ -3,3 +3,4 @@\n a\n-b\n+B\n+c\n d\n@@ -9,1 +0,0 @@\n-gone\n")
  const gutters = [...document.querySelectorAll<HTMLElement>("[data-gutter]")].map(row => row.dataset.gutter)
  expect(gutters).toEqual([
    "    3     3",
    "    4      ",
    "          4",
    "          5",
    "    5     6",
    "    9      ",
  ])
  const reviewed = patch()
  history.append(edit(2, "a", ["+late"]))
  session()
  expect(patch()).toBe(reviewed)
  copy().click()
  await vi.waitFor(() => expect(find(".change-review [role=status]").textContent).toBe("已复制补丁"))
  expect(writeText).toHaveBeenCalledExactlyOnceWith(reviewed)
  const wrap = find<HTMLInputElement>(".change-review input")
  wrap.click()
  expect(find(".change-view").classList.contains("wrap")).toBe(wrap.checked)
  wrap.click()
})

test("credentials and HTML in paths or hunks stay out of the DOM, clipboard and conversation export", () => {
  const history = historyOf([
    edit(
      1,
      "token=private-label\n@@ forged",
      [
        "+<img src=x>",
        "+password=private-value",
        "+-----BEGIN PRIVATE KEY-----",
        "+private-body",
        "+-----END PRIVATE KEY-----",
      ],
      true,
    ),
  ])
  cards()[0].click()
  expect(document.querySelector("img")).toBeNull()
  expect(document.body.innerHTML).not.toMatch(/private-(label|value|body)/)
  expect(find(".change-review").textContent).toContain("已遮挡疑似敏感内容")
  copy().click()
  expect(writeText).toHaveBeenCalledExactlyOnceWith(patch())
  expect(patch()).not.toContain("\n@@ forged")
  const replay = replayReview("session", history.messages, true, true).review()
  expect(replay).toBeTruthy()
  const exports = [conversationText("session", history.messages, true, true), JSON.stringify(replay)]
  for (const text of exports) expect(text).not.toMatch(/private|<img|fileChange|forged/)
})

test("distinct masked filenames remain separate files and empty tool outputs add no empty disclosure", () => {
  const history = historyOf([
    { ...edit(1, "token=first", ["+one"], true), text: "" },
    { ...edit(2, "token=second", ["+two"], true), text: "" },
  ])
  expect(history.root.querySelector("details")).toBeNull()
  cards()[0].click()
  const picker = find<HTMLSelectElement>(".change-review select")
  expect(picker.options).toHaveLength(2)
  expect(picker.options[0].text).toBe(picker.options[1].text)
  expect(patch()).toContain("+one")
  expect(patch()).not.toContain("+two")
  picker.selectedIndex = 1
  picker.dispatchEvent(new Event("change"))
  expect(patch()).toContain("+two")
  expect(document.body.innerHTML).not.toMatch(/token=(first|second)/)
})

test("empty creation is visible, no patch is invented and denied clipboard access allows manual copying", async () => {
  const history = historyOf([user(1), { role: "tool", text: "not structured", seq: 2 }])
  expect(cards()).toHaveLength(0)
  history.changes.setRunning(true)
  history.append(edit(3, "empty", [], true))
  expect(cards()).toHaveLength(0)
  history.changes.setRunning(false)
  cards()[0].click()
  expect(copy().disabled).toBe(true)
  expect(patch()).toContain("空文件")
  history.suspend()
  expect(document.querySelector("dialog")).toBeNull()
  history.snapshot({
    type: "snapshot",
    sessionId: "session",
    scope: "new",
    messages: [edit(4, "b", ["+b"], true)],
  })
  cards()[0].click()
  writeText.mockRejectedValueOnce(new Error("private"))
  copy().click()
  await vi.waitFor(() => expect(find(".change-review [role=status]").textContent).toContain("手动复制"))
  expect(window.getSelection()?.toString()).toEqual(patch())
  expect(document.body.innerHTML).not.toContain("private")
  const stale = copy()
  history.clear("another")
  stale.click()
  expect(writeText).toHaveBeenCalledTimes(1)
  expect(cards()).toHaveLength(0)
})

test("older pages join a split turn without double counting and relabeling closes the old review", async () => {
  const history = historyOf([edit(3, "a", ["-a", "+b"])], false, true)
  cards()[0].click()
  expect(find(".change-review").textContent).toContain("还有更早的消息未加载。")
  find<HTMLDialogElement>("dialog").close()
  api.history.mockResolvedValueOnce({
    messages: [user(1), edit(2, "a", ["+a"], true)],
    beforeSeq: 1,
    hasMore: false,
  })
  find<HTMLButtonElement>(".older").click()
  await vi.waitFor(() => expect(cards()[0].textContent).toContain("+2−1"))
  expect(cards()).toHaveLength(1)
  cards()[0].click()
  expect(find(".change-review").textContent).not.toContain("还有更早的消息未加载。")
  expect(patch()).toContain("--- /dev/null")
  await applyLanguage("en")
  history.relabel()
  expect(document.querySelector("dialog")).toBeNull()
  expect(cards()[0].textContent).toContain("Turn changes")
  expect(cards()).toHaveLength(1)
})
