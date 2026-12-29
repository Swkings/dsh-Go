// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { ChatHistory } from "./chatHistory"
import { applyLanguage, languages, tr } from "./i18n"
import { toolOutput } from "./toolOutput"

vi.mock("./api", () => ({ api: {} }))
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: () => false } }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))
const writeText = vi.fn(async (_: string) => {})
const numbered = (n: number) => Array.from({ length: n }, (_, i) => "line " + (i + 1)).join("\n")
const q = <T extends HTMLElement = HTMLButtonElement>(root: ParentNode, selector: string) =>
  root.querySelector<T>(selector)!
const control = (root: ParentNode, name: string) => q(root, 'button[aria-label="' + name + '"]')
const dialog = () => q<HTMLDialogElement>(document, "dialog.tool-output-page[open]")
const pageBody = () => q<HTMLPreElement>(dialog(), "pre")

beforeEach(() => {
  vi.stubGlobal("navigator", { clipboard: { writeText }, languages: ["zh"] })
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
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  await applyLanguage("zh")
})

function display(text: string, running = false) {
  const history = new ChatHistory(
    document.createElement("div"),
    document.createElement("button"),
    vi.fn(),
    vi.fn(),
  )
  document.body.append(history.root)
  history.clear("s")
  history.snapshot({
    type: "snapshot",
    sessionId: "s",
    scope: "one",
    running,
    turns: [{ seq: 1, start: true, completed: false, turn: 1 }],
    messages: [
      { role: "tool", seq: 2, text: "bash", toolStart: true, toolCallId: "a" },
      { role: "tool", seq: 3, text, toolCallId: "a" },
    ],
  })
  const log = q<HTMLDetailsElement>(history.root, '[data-seq="3"] details')
  log.open = true
  return { history, log, open: q(log, ".tool-output-more button") }
}

it("preserves the original short tool well through the exact line and character limits", () => {
  for (const text of [numbered(200), "a".repeat(16000)]) {
    const well = toolOutput(text)
    expect(well.tagName).toBe("PRE")
    expect(well.textContent).toBe(text)
  }
  expect(toolOutput(numbered(201)).textContent).toContain("中间省略 1 行")
  expect(toolOutput("x".repeat(16001)).textContent).toContain("中间省略 1 个字符")
})

it("keeps sixty leading and 140 trailing lines, opens from either control and copies the entire result", async () => {
  const text = numbered(5000)
  const { history, log, open } = display(text)
  const lines = q(log, "pre").textContent!.split("\n")
  expect(lines.length).toBe(201)
  expect(lines.slice(59, 62)).toEqual(["line 60", "中间省略 4,800 行", "line 4861"])
  expect(lines.at(-1)).toBe("line 5000")
  expect(log.textContent).not.toContain("line 2500")
  expect(history.messages[1].text).toBe(text)
  const gap = q(log, ".tool-output-gap")
  gap.click()
  expect(pageBody().textContent!.startsWith("line 1\n")).toBe(true)
  expect(pageBody().textContent).not.toContain("line 2500")
  control(dialog(), "跳到末尾").click()
  expect(pageBody().textContent!.endsWith("line 5000")).toBe(true)
  expect(control(dialog(), "下一页").disabled).toBe(true)
  control(dialog(), "回到开头").click()
  expect(pageBody().textContent!.startsWith("line 1\n")).toBe(true)
  expect(writeText).not.toHaveBeenCalled()
  control(dialog(), "复制全文").click()
  expect(writeText).toHaveBeenCalledWith(text)
  await vi.waitFor(() => expect(dialog().textContent).toContain("已复制"))
  dialog().dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }))
  expect(dialog()).toBeNull()
  expect(document.activeElement).toBe(gap)
  open.click()
  control(dialog(), "关闭").click()
  expect(document.activeElement).toBe(open)
  expect(log.open).toBe(true)
})

it("reconstructs mixed line endings and a huge JSON line page by page without splitting a surrogate or CRLF", () => {
  const text =
    "x".repeat(3999) +
    "😀" +
    "b".repeat(798) +
    "😀" +
    "c".repeat(3999) +
    "\r\n" +
    "🚲".repeat(12900) +
    "\nlast"
  const { open, log } = display(text)
  expect(!/[\uD800-\uDFFF]/u.test(log.textContent!)).toBe(true)
  open.click()
  const all: string[] = []
  for (;;) {
    const page = pageBody().textContent!
    expect(!/[\uD800-\uDFFF]/u.test(page)).toBe(true)
    expect(page.endsWith("\r")).toBe(false)
    expect(page.length).toBeLessThanOrEqual(4000)
    all.push(page)
    const next = control(dialog(), "下一页")
    if (next.disabled) break
    next.click()
  }
  expect(all.join("")).toBe(text)
  control(dialog(), "上一页").click()
  expect(pageBody().textContent).toBe(all.at(-2))
  const seek = q<HTMLInputElement>(dialog(), "input[type=range]")
  seek.value = "3"
  seek.dispatchEvent(new Event("input"))
  expect(pageBody().textContent).toBe(all[2])
  expect(seek.getAttribute("aria-valuetext")).toBe("第 3 / " + all.length + " 页")
})

it("loads just the requested segment of a megabyte line and preserves ANSI style across preview and page cuts", () => {
  const text = "a".repeat(2_000_000)
  const { log, open } = display("\x1b[31m" + text + "\x1b[0m")
  expect(log.textContent).toContain("中间省略 1,984,000 个字符")
  expect(log.textContent).toContain("共 1 行 · 2,000,000 字")
  const spans = Array.from(log.querySelectorAll<HTMLSpanElement>("pre span"))
  expect(spans.map(span => span.textContent!.length)).toEqual([4800, 11200])
  expect(spans[0].style.color).toBeTruthy()
  expect(spans[1].style.color).toBe(spans[0].style.color)
  open.click()
  control(dialog(), "跳到末尾").click()
  expect(pageBody().textContent!.length).toBe(4000)
  expect(q(pageBody(), "span").style.color).toBe(spans[0].style.color)
  expect(dialog().textContent).not.toContain("\x1b")
  control(dialog(), "复制全文").click()
  expect(writeText).toHaveBeenCalledWith(text)
})

it("renders only numeric styling, keeping hyperlinks, terminal commands and markup inert", () => {
  const link = "\x1b]8;;https://example.invalid/private\x07"
  const content = toolOutput(
    link +
      "label\x1b]8;;\x1b\\\x1b[2K" +
      "\x1b[1;3;4;38;2;10;20;30;48;5;208merror\x1b[0m<img src='x' onerror='run()'>",
  )
  expect(content.textContent).toBe("labelerror<img src='x' onerror='run()'>")
  expect(content.querySelector("a,img,script")).toBeNull()
  const error = q(content, "span")
  expect(error.textContent).toBe("error")
  expect(error.style.color).toBe("rgb(10, 20, 30)")
  expect(error.style.backgroundColor).toBe("rgb(255, 135, 0)")
  expect(error.style.fontWeight).toBe("bold")
  expect(error.style.fontStyle).toBe("italic")
  expect(error.style.textDecoration).toBe("underline")
  expect(content.lastElementChild?.getAttribute("style")).toBeFalsy()
  const repeated = toolOutput("\x1b[32m" + "ab\x1b[1mcd".repeat(20000))
  expect(repeated.querySelectorAll("span").length).toBeLessThan(5)
  expect(toolOutput("\x1b[" + "1;".repeat(10000) + "m tail").textContent).toBe(" tail")
})

it("masks across color changes and the clipped middle before display or clipboard, without echoing platform errors", async () => {
  const secret = "synthetic-only"
  const token = "tok\x1b[32men=\x1b[0m" + secret
  const text = token + "\n" + numbered(1200) + "\n" + token + "\n" + numbered(1200) + "\n" + token
  const { log, open } = display(text)
  expect(log.innerHTML).not.toContain(secret)
  open.click()
  expect(dialog().textContent).toContain("token=••••••")
  writeText.mockRejectedValueOnce(new Error(secret))
  control(dialog(), "复制全文").click()
  await vi.waitFor(() => expect(dialog().textContent).toContain("无法访问剪贴板"))
  expect(document.body.innerHTML).not.toContain(secret)
  expect(writeText.mock.calls[0][0]).toBe(text.replaceAll(token, "token=••••••"))
})

it("keeps the reader accessible during turn folding, discards old targets on suspend and clears it on repaint", () => {
  const { history, open } = display(numbered(410), true)
  open.click()
  const reader = dialog()
  history.turnStatus({
    type: "status",
    running: false,
    sessionId: "s",
    scope: "one",
    turns: [{ seq: 4, start: false, completed: true, turn: 1 }],
  })
  expect(open.closest(".turn-hidden")).toBeTruthy()
  expect(reader.open && reader.isConnected).toBe(true)
  expect(reader.closest(".turn-hidden")).toBeNull()
  history.suspend()
  expect(reader.open).toBe(false)
  control(reader, "复制全文").click()
  expect(writeText).not.toHaveBeenCalled()
  open.click()
  expect(dialog()).toBeNull()
  history.clear("different")
  open.click()
  expect(dialog()).toBeNull()
  const fresh = display(numbered(500))
  fresh.open.click()
  const latest = dialog()
  fresh.history.relabel()
  expect(latest.open).toBe(false)
  expect(dialog()).toBeNull()
})

it("labels the reading controls in all supported languages", async () => {
  for (const lang of Object.keys(languages)) {
    await applyLanguage(lang)
    const { open } = display(numbered(5000))
    expect(open.textContent).toBe(tr("查看全部"))
    open.click()
    for (const title of ["复制全文", "上一页", "下一页", "回到开头", "跳到末尾", "关闭"] as const)
      expect(control(dialog(), tr(title))).toBeTruthy()
    expect(q(dialog(), "input").getAttribute("aria-label")).toBe(tr("页码"))
    control(dialog(), tr("关闭")).click()
  }
})
