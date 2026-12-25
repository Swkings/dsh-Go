// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { Composer, Draft } from "./composer"
import { References } from "./references"

const lookup = vi.hoisted(() => vi.fn())
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({ References: lookup }))
vi.mock("./api", () => ({ api: {} }))

const file = { path: "src/main.ts" }
const folder = { path: "Project A", directory: true }
const session = {
  sessionId: "s2",
  title: "Fix ] issue",
  cwd: "/work/b",
  mention: "@[Fix \\] issue](dsh-session:InMyIg)",
}

let input: HTMLTextAreaElement
let picker: References
const options = () => [...picker.root.querySelectorAll<HTMLButtonElement>('[role="option"]')]
const current = () => picker.root.querySelector('[aria-selected="true"]')
const enter = (text: string, at = text.length) => {
  input.value = text
  input.setSelectionRange(at, at)
  input.dispatchEvent(new Event("input"))
}
const key = (key: string, more?: KeyboardEventInit) => {
  const event = new KeyboardEvent("keydown", { key, cancelable: true, ...more })
  expect(picker.keydown(event)).toBe(event.defaultPrevented)
  return event.defaultPrevented
}
const tick = (time = 0) => vi.advanceTimersByTimeAsync(time)
function deferred() {
  let resolve!: (rows: unknown[]) => void
  const request = Object.assign(new Promise<unknown[]>(ok => (resolve = ok)), { cancel: vi.fn() })
  return { request, resolve }
}

beforeEach(() => {
  vi.useFakeTimers()
  lookup
    .mockReset()
    .mockImplementation(async (_id, _scope, kind) => (kind === "file" ? [file, folder] : [session]))
  input = document.createElement("textarea")
  picker = new References(input)
  document.body.append(picker.root, input)
  picker.bind("s1", "scope")
  input.focus()
})

afterEach(() => {
  picker.close()
  document.body.replaceChildren()
  vi.useRealTimers()
})

it("stays private until bound and ignores emails, line breaks, completed mentions and selections", async () => {
  picker.bind("", "")
  enter("@ma")
  picker.bind("s1", "")
  enter("@ma")
  picker.bind("s1", "scope")
  for (const text of ["test@example.org", "@ma\nhello", 'x @"my file"', "@[foo](dsh-session:InMyIg)"]) enter(text)
  input.value = "@ma"
  input.setSelectionRange(1, 3)
  input.dispatchEvent(new Event("select"))
  await tick(200)
  expect(lookup).not.toHaveBeenCalled()
  expect(picker.root.hidden).toBe(true)
})

it("selects only at the caret and preserves the suffix, existing whitespace and UTF-16 offsets", async () => {
  enter("🐳\n看 @ma 然后", "🐳\n看 @ma".length)
  await tick()
  expect(lookup.mock.calls).toEqual([
    ["s1", "scope", "file", "ma"],
    ["s1", "scope", "session", "ma"],
  ])
  expect(current()?.textContent).toContain("main.ts")
  expect(input.getAttribute("aria-activedescendant")).toBe(current()!.id)
  const event = vi.fn()
  input.addEventListener("input", event)
  expect(key("Enter")).toBe(true)
  expect(input.value).toBe("🐳\n看 @src/main.ts 然后")
  expect(input.selectionStart).toBe("🐳\n看 @src/main.ts ".length)
  expect(event).toHaveBeenCalledOnce()
  expect(input.hasAttribute("aria-activedescendant")).toBe(false)
})

it("wraps keyboard selection, keeps bare @ neutral and inserts the exact host session syntax", async () => {
  enter("@")
  await tick()
  expect(current()).toBeNull()
  expect(picker.pickHighlighted()).toBe(false)
  expect(key("ArrowUp")).toBe(true)
  expect(current()?.textContent).toContain("Fix ] issue")
  expect(key("ArrowDown")).toBe(true)
  expect(current()?.textContent).toContain("main.ts")
  key("ArrowUp")
  expect(key("Enter")).toBe(true)
  expect(input.value).toBe(session.mention + " ")
  enter("@")
  await tick()
  expect(options()[0].textContent).toContain(session.title)
  expect(picker.root.textContent).toContain("最近引用")
  picker.bind("s1", "new")
  enter("@")
  await tick()
  expect(picker.root.textContent).not.toContain("最近引用")
})

it("filters unsafe paths and preserves quotes even when the completed name needs none", async () => {
  lookup.mockResolvedValueOnce([{ path: 'has"quote' }, { path: "new\nline" }, file])
  enter('@"ma')
  await tick()
  expect(lookup).toHaveBeenCalledExactlyOnceWith("s1", "scope", "file", "ma")
  expect(options()).toHaveLength(1)
  expect(key("Tab")).toBe(true)
  expect(input.value).toBe('@"src/main.ts" ')
})

it.each(["Tab", "pointer"])("opens a folder with %s, then picks a child file", async method => {
  enter("@Pro")
  await tick()
  lookup.mockResolvedValueOnce([{ path: "Project A/sub.txt" }])
  if (method === "Tab") {
    key("ArrowDown")
    key("Tab")
  } else picker.root.querySelector<HTMLButtonElement>(".references-row .icon-button")!.click()
  expect(input.value).toBe('@"Project A/')
  await tick(120)
  expect(lookup).toHaveBeenLastCalledWith("s1", "scope", "file", "Project A/")
  expect(lookup).toHaveBeenCalledTimes(3)
  options()[0].click()
  expect(input.value).toBe('@"Project A/sub.txt" ')
  expect(picker.root.hidden).toBe(true)
})

it("selects a quoted directory as a finished chip on Enter and recognizes the next @ token", async () => {
  enter("@Pro")
  await tick()
  key("ArrowDown")
  key("Enter")
  expect(input.value).toBe('@"Project A/ ')
  expect(picker.root.hidden).toBe(true)
  enter(input.value + "and @se")
  await tick()
  expect(lookup).toHaveBeenLastCalledWith("s1", "scope", "session", "se")
})

it("does not query during IME composition or consume its keys and respects Shift+Enter", async () => {
  input.dispatchEvent(new CompositionEvent("compositionstart"))
  enter("@拼")
  await tick(150)
  expect(lookup).not.toHaveBeenCalled()
  input.dispatchEvent(new CompositionEvent("compositionend"))
  await tick()
  expect(lookup).toHaveBeenCalledTimes(2)
  for (const init of [{ isComposing: true }, { keyCode: 229 }, { shiftKey: true }])
    expect(key("Enter", init)).toBe(false)
  expect(input.value).toBe("@拼")
})

it("drops the previous options immediately, including retained callbacks with identical paths", async () => {
  enter("@m")
  await tick()
  const stale = options()[0]
  enter("@ma")
  stale.click()
  expect(options()).toHaveLength(0)
  expect(picker.pickHighlighted()).toBe(false)
  await tick(119)
  expect(lookup).toHaveBeenCalledTimes(2)
  await tick(1)
  expect(lookup).toHaveBeenCalledTimes(4)
  stale.click()
  expect(input.value).toBe("@ma")
  options()[0].click()
  expect(input.value).toBe("@src/main.ts ")
})

it("never opens an old composition on a newly bound scope", async () => {
  input.dispatchEvent(new CompositionEvent("compositionstart"))
  enter("@草稿")
  picker.bind("next", "other")
  input.dispatchEvent(new CompositionEvent("compositionend"))
  await tick(150)
  expect(lookup).not.toHaveBeenCalled()
  enter("@新的")
  await tick()
  expect(lookup).toHaveBeenCalledWith("next", "other", "file", "新的")
})

it("ignores stale controls on caret movement, blur and dismissal, then waits for a new token", async () => {
  enter("@m")
  await tick()
  const stale = options()[0]
  input.setSelectionRange(0, 2)
  stale.click()
  expect(input.value).toBe("@m")
  input.blur()
  stale.click()
  expect(input.value).toBe("@m")
  input.focus()
  enter("@m")
  await tick()
  const old = options()[0]
  expect(key("Escape")).toBe(true)
  old.click()
  enter("@more")
  await tick(200)
  expect(picker.root.hidden).toBe(true)
  expect(input.value).toBe("@more")
  enter("@more @m")
  await tick()
  expect(picker.root.hidden).toBe(false)
})

it.each(["scope", "close", "new input"])("cancels pending calls on %s and discards late rows", async action => {
  const a = deferred(),
    b = deferred()
  lookup.mockReturnValueOnce(a.request).mockReturnValueOnce(b.request)
  enter("@a")
  if (action === "scope") picker.bind("s1", "scope-2")
  if (action === "close") picker.close()
  if (action === "new input") enter("@ab")
  expect(a.request.cancel).toHaveBeenCalledOnce()
  expect(b.request.cancel).toHaveBeenCalledOnce()
  a.resolve([{ path: "late.txt" }])
  b.resolve([session])
  await tick()
  expect(options()).toHaveLength(0)
})

it("keeps files when one domain fails and never inserts unstructured host text", async () => {
  lookup.mockResolvedValueOnce([file]).mockRejectedValueOnce(new Error("raw failure"))
  enter("@m")
  await tick()
  expect(options()).toHaveLength(1)
  expect(picker.root.textContent).not.toContain("raw failure")
  lookup.mockResolvedValueOnce(null).mockResolvedValueOnce([{ ...session, mention: "unexpected\ncommand" }])
  enter("@ma")
  await tick(120)
  expect(options()).toHaveLength(0)
  expect(picker.root.textContent).toContain("没有匹配")
})

it("passes a single insert through the composer's ordinary input path before an explicit send", async () => {
  const send = vi.fn(async () => {})
  const composer = new Composer(send, vi.fn(), { session: true })
  const draft = new Draft()
  composer.fill(draft, false)
  composer.bindSession("s1", "scope")
  document.body.replaceChildren(composer.root)
  input = composer.root.querySelector("textarea")!
  input.focus()
  enter("@m")
  await tick()
  const submit = composer.root.querySelector<HTMLButtonElement>('button[type="submit"]')!
  const down = new MouseEvent("mousedown", { bubbles: true, cancelable: true })
  submit.dispatchEvent(down)
  expect(down.defaultPrevented).toBe(true)
  submit.click()
  expect(send).not.toHaveBeenCalled()
  expect(draft.text).toBe("@src/main.ts ")
  submit.click()
  expect(send).toHaveBeenCalledOnce()
})
