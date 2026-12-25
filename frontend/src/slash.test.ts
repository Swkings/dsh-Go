// @vitest-environment jsdom
import { CancellablePromise } from "@wailsio/runtime/cancellable"
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { Composer, Draft } from "./composer"
import { SlashPicker, type SlashRow } from "./slash"
import { catalog, exact, matches, parse } from "./slashCommands"

const service = vi.hoisted(() => ({ References: vi.fn() }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("./api", () => ({ api: { commands: (id: string, scope: string) => load(id, scope) } }))

const plan = {
  name: "plan",
  definitionId: "@deepseek-ai/dsh-plan-mode",
  takesInput: true,
  hint: "host hint",
}
const commands: SlashRow[] = [
  plan,
  { name: "compact" },
  { name: "permission", takesInput: true },
  { name: "code-review", skill: true, description: "Review code" },
  { name: "custom", description: "host command" },
]
const execute = vi.fn()
const load = vi.fn<(id: string, scope: string) => Promise<SlashRow[]>>()
let picker: SlashPicker
let input: HTMLTextAreaElement
let attached: boolean
const option = (name: string) =>
  [...picker.root.querySelectorAll<HTMLButtonElement>('[role="option"]')].find(
    row => row.querySelector("code")?.textContent === "/" + name,
  )!
const selected = () => picker.root.querySelector("[aria-selected=true] code")?.textContent
const tick = () => new Promise<void>(resolve => setTimeout(resolve, 0))
function type(text: string, caret = text.length) {
  input.value = text
  input.setSelectionRange(caret, caret)
  input.dispatchEvent(new Event("input"))
}
function key(key: string, more?: KeyboardEventInit) {
  const event = new KeyboardEvent("keydown", { key, cancelable: true, ...more })
  expect(picker.keydown(event)).toBe(event.defaultPrevented)
  return event.defaultPrevented
}
function deferred() {
  let resolve!: (rows: SlashRow[]) => void
  const call = Object.assign(new Promise<SlashRow[]>(done => (resolve = done)), { cancel: vi.fn() })
  load.mockReturnValueOnce(call)
  return { call, resolve }
}

beforeEach(() => {
  vi.resetAllMocks()
  load.mockResolvedValue(commands)
  attached = false
  input = document.createElement("textarea")
  picker = new SlashPicker(input, load, execute, () => attached)
  document.body.innerHTML = '<div id="notice"></div>'
  document.body.append(picker.root, input)
  picker.bind("chat", "scope")
  input.focus()
})
afterEach(() => {
  picker.close()
  document.body.replaceChildren()
})

it("parses leading whitespace, keeps exact rest and sorts aliases, substrings and subsequences", () => {
  expect(parse("  /plan\t前提\n步骤")).toEqual({ leading: 2, token: "plan", rest: "\t前提\n步骤" })
  expect(parse("text /model")).toBeUndefined()
  const list = catalog([{ name: "other-plan" }, { name: "pipeline-action" }, { name: "plan-b" }, plan])
  expect(exact(list, "计划")?.name).toBe("plan")
  expect(matches(list, "PLan").map(row => row.name)).toEqual(["plan", "plan-b", "other-plan", "pipeline-action"])
})

it("reserves app names, keeps the host over skills and never borrows a first-party label for overrides", () => {
  const list = catalog([
    { name: "new", skill: true },
    { name: "MODEL" },
    { name: "export", description: "web download" },
    { name: "other", skill: true },
    { name: "other" },
    { ...plan, definitionId: "custom", description: "Override" },
  ])
  expect(list.filter(row => row.kind === "app").map(row => row.name)).toEqual([
    "new",
    "model",
    "export",
    "terminal",
    "features",
  ])
  expect(exact(list, "other")?.kind).toBe("host")
  expect(exact(list, "plan")).toMatchObject({ label: "plan", description: "Override", hint: "host hint" })
  expect(exact(list, "计划")).toBeUndefined()
})

it("does not fetch before a leading slash and lets plain messages, paths and unknown commands through", async () => {
  type("hello /plan")
  expect(await picker.submit()).toBe(false)
  expect(picker.root.hidden).toBe(true)
  expect(load).not.toHaveBeenCalled()
  for (const draft of ["/tmp/project", "/unknown arg", "/unknown"]) {
    type(draft)
    expect(await picker.submit()).toBe(false)
  }
  expect(load).toHaveBeenCalledExactlyOnceWith("chat", "scope")
  expect(execute).not.toHaveBeenCalled()
})

it("never runs a bare slash on submit, and supports explicit keyboard selection and wrapping", async () => {
  type("/")
  expect(await picker.submit()).toBe(true)
  await tick()
  expect(selected()).toBeUndefined()
  expect(execute).not.toHaveBeenCalled()
  expect(key("ArrowDown")).toBe(true)
  expect(selected()).toBe("/new")
  key("ArrowUp")
  expect(selected()).toBe("/code-review")
  key("ArrowDown")
  expect(input.getAttribute("aria-activedescendant")).toBe(option("new").id)
  expect(key("Enter")).toBe(true)
  expect(execute).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ kind: "app", name: "new" }), "/new")
  expect(picker.root.hidden).toBe(true)
})

it("executes a full localized or case-insensitive command and preserves argument whitespace", async () => {
  type("  /计划\t需求\n细节")
  expect(await picker.submit()).toBe(true)
  expect(execute).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ kind: "host", name: "plan" }),
    "/plan\t需求\n细节",
  )
  type("/COMPACT")
  expect(await picker.submit()).toBe(true)
  expect(execute).toHaveBeenLastCalledWith(expect.objectContaining({ name: "compact" }), "/compact")
})

it.each(["click", "submit"])("only completes a fuzzy no-input match on %s", async mode => {
  type("  /cmp")
  await tick()
  expect(selected()).toBe("/compact")
  expect(option("compact").textContent).toContain("命令 · 填入")
  if (mode === "click") option("compact").click()
  else expect(await picker.submit()).toBe(true)
  expect(input.value).toBe("  /compact ")
  expect(execute).not.toHaveBeenCalled()
})

it("inserts a command that takes input; hints disappear for arguments and later lines", async () => {
  type("/plan")
  await tick()
  option("plan").click()
  expect(execute).not.toHaveBeenCalled()
  expect(input.value).toBe("/plan ")
  expect(picker.root.textContent).toContain("[off | 要求]")
  type("/plan task", 6)
  expect(picker.root.hidden).toBe(true)
  type("/plan \n")
  expect(picker.root.hidden).toBe(true)
  type("/permission read-only")
  expect(await picker.submit()).toBe(true)
  expect(execute).toHaveBeenCalledExactlyOnceWith(
    expect.objectContaining({ name: "permission" }),
    "/permission read-only",
  )
})

it("preserves a draft after the caret and replaces known names as a whole", async () => {
  type("  /已有文字", 3)
  await tick()
  option("compact").click()
  expect(input.value).toBe("  /compact 已有文字")
  expect(input.selectionStart).toBe("  /compact ".length)
  expect(execute).not.toHaveBeenCalled()
  type("/compact", 4)
  expect(option("compact").textContent).toContain("命令 · 执行")
  option("compact").click()
  expect(execute).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ name: "compact" }), "/compact")
})

it("sends skills and attachment-bearing input as ordinary prompts", async () => {
  type("/code")
  await tick()
  option("code-review").click()
  expect(input.value).toBe("/code-review ")
  for (const text of ["/code-review", "/code-review now"]) {
    type(text)
    expect(await picker.submit()).toBe(false)
  }
  type("/compact")
  const stale = option("compact")
  attached = true
  stale.click()
  expect(await picker.submit()).toBe(false)
  type("/model")
  expect(picker.root.hidden).toBe(true)
  expect(await picker.submit()).toBe(false)
  expect(execute).not.toHaveBeenCalled()
})

it("does not intercept IME or Shift+Enter; dismissal lasts until a new slash", async () => {
  input.dispatchEvent(new CompositionEvent("compositionstart"))
  type("/计")
  expect(load).not.toHaveBeenCalled()
  input.dispatchEvent(new CompositionEvent("compositionend"))
  await tick()
  expect(key("Enter", { isComposing: true })).toBe(false)
  expect(key("Enter", { shiftKey: true })).toBe(false)
  expect(key("ArrowDown", { keyCode: 229 })).toBe(false)
  expect(key("Escape")).toBe(true)
  type("/计划")
  expect(picker.root.hidden).toBe(true)
  type("/")
  expect(picker.root.hidden).toBe(false)
  input.blur()
  expect(picker.root.hidden).toBe(true)
  expect(execute).not.toHaveBeenCalled()
})

it("reuses only this host's commands for new chats and resets the catalog on connection changes", async () => {
  type("/")
  await tick()
  picker.bind("", "")
  type("/")
  expect(option("custom")).toBeDefined()
  expect(option("code-review")).toBeUndefined()
  expect(option("export")).toBeUndefined()
  picker.reset()
  type("/")
  expect(option("custom")).toBeUndefined()
  expect(option("new")).toBeDefined()
  type("/plan test")
  expect(await picker.submit()).toBe(true)
  expect(execute).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ name: "plan" }), "/plan test")
  expect(load).toHaveBeenCalledOnce()
})

it("does not send known names as prompts while the catalog is unavailable, and never replays them", async () => {
  type("/")
  await tick()
  load.mockRejectedValueOnce(new Error("private diagnostic"))
  picker.refresh()
  type("/custom task")
  expect(await picker.submit()).toBe(true)
  expect(document.querySelector("#notice")!.textContent).toContain("未能加载主机指令")
  expect(document.body.textContent).not.toContain("private diagnostic")
  load.mockRejectedValueOnce(new Error("offline"))
  type("/plan off")
  expect(await picker.submit()).toBe(true)
  expect(input.value).toBe("/plan off")
  picker.bind("chat", "")
  type("/计划 off")
  expect(await picker.submit()).toBe(true)
  expect(document.querySelector("#notice")!.textContent).toContain("正在同步")
  picker.bind("child", "sub", true)
  type("/plan")
  expect(await picker.submit()).toBe(false)
  expect(execute).not.toHaveBeenCalled()
})

it.each(["reset", "switch", "close", "edit", "refresh"])(
  "invalidates stale command lookups and sends after %s",
  async action => {
    const { call, resolve } = deferred()
    type("/plan off")
    const pending = picker.submit()
    if (action === "reset") picker.reset()
    if (action === "switch") picker.bind("other", "scope-2")
    if (action === "close") picker.close()
    if (action === "edit") type("edited")
    if (action === "refresh") picker.refresh()
    resolve(commands)
    expect(await pending).toBe(true)
    expect(call.cancel).toHaveBeenCalledOnce()
    expect(execute).not.toHaveBeenCalled()
    picker.bind("", "")
    type("/")
    expect(option("custom")).toBeUndefined()
  },
)

it("does not run a retained row after a catalog refresh and coalesces concurrent submits", async () => {
  type("/")
  await tick()
  const stale = option("compact")
  const { resolve } = deferred()
  picker.refresh()
  stale.click()
  type("/plan off")
  const first = picker.submit(),
    second = picker.submit()
  resolve(commands)
  await Promise.all([first, second])
  expect(execute).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ name: "plan" }), "/plan off")
})

it("hides export when unavailable and invalidates its old action", async () => {
  type("/")
  await tick()
  const old = option("export")
  picker.setExportAvailable(false)
  expect(option("export")).toBeUndefined()
  old.click()
  expect(execute).not.toHaveBeenCalled()
  picker.setExportAvailable(true)
  expect(option("export")).toBeDefined()
})

it("retains the keyboard choice as the host portion of the menu arrives", async () => {
  const { resolve } = deferred()
  type("/")
  key("ArrowUp")
  expect(selected()).toBe("/features")
  resolve(commands)
  await tick()
  expect(selected()).toBe("/features")
  key("Enter")
  expect(execute).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ name: "features" }), "/features")
})

function composer() {
  const send = vi.fn(async (_draft: Draft) => {})
  const command = vi.fn(async () => true)
  const view = new Composer(send, vi.fn(), { session: true, command })
  view.fill(new Draft(), false)
  document.body.append(view.root)
  view.bindSession("chat", "scope")
  picker = view.slash!
  input = view.root.querySelector("textarea")!
  input.focus()
  const click = () => {
    const submit = view.root.querySelector<HTMLButtonElement>('button[type="submit"]')!
    const event = new MouseEvent("mousedown", { bubbles: true, cancelable: true })
    if (submit.dispatchEvent(event)) submit.focus()
    submit.click()
  }
  return { view, send, command, click }
}

it("picks a file inside slash arguments first without losing it, then submits the exact command", async () => {
  const { view, send, command, click } = composer()
  service.References.mockImplementation(async (_id, _scope, kind) =>
    kind === "file" ? [{ path: "src/main.ts" }] : [],
  )
  type("/plan @ma")
  await tick()
  expect(view.references!.root.hidden).toBe(false)
  expect(picker.root.hidden).toBe(true)
  expect(input.getAttribute("aria-activedescendant")).toMatch(/^references-/)
  click()
  await tick()
  expect(input.value).toBe("/plan @src/main.ts ")
  expect(command).not.toHaveBeenCalled()
  expect(view.references!.root.hidden).toBe(true)
  click()
  await tick()
  expect(command).toHaveBeenCalledExactlyOnceWith(
    expect.any(Draft),
    expect.objectContaining({ name: "plan" }),
    "/plan @src/main.ts ",
  )
  expect(send).not.toHaveBeenCalled()
})

it("uses one pending lookup for the send button and never retries as an ordinary prompt", async () => {
  const { send, command, click } = composer()
  const { resolve, call } = deferred()
  type("/plan off")
  click()
  expect(call.cancel).not.toHaveBeenCalled()
  expect(load).toHaveBeenCalledOnce()
  expect(command).not.toHaveBeenCalled()
  resolve(commands)
  await tick()
  expect(command).toHaveBeenCalledOnce()
  expect(send).not.toHaveBeenCalled()
})

it("cancels the Wails catalog promise on a scope switch without running or sending", async () => {
  const { view, send, command, click } = composer()
  const cancelled = vi.fn()
  const call = new CancellablePromise<SlashRow[]>(() => {}, cancelled)
  load.mockReturnValueOnce(call.then(rows => rows))
  type("/plan off")
  click()
  view.bindSession("chat", "new-scope")
  await tick()
  expect(cancelled).toHaveBeenCalledOnce()
  expect(command).not.toHaveBeenCalled()
  expect(send).not.toHaveBeenCalled()
})

it.each(["blur", "escape"])("retires a pending submit on %s without a prompt fallback", async action => {
  const { send, command, click } = composer()
  const { resolve, call } = deferred()
  type("/plan")
  click()
  if (action === "blur") input.blur()
  else expect(key("Escape")).toBe(true)
  resolve(commands)
  await tick()
  expect(call.cancel).toHaveBeenCalledOnce()
  expect(command).not.toHaveBeenCalled()
  expect(send).not.toHaveBeenCalled()
  expect(input.value).toBe("/plan")
})

it("makes full commands, fuzzy completion, skills, and unknown prompts mutually exclusive on Enter", async () => {
  const { send, command } = composer()
  const enter = async () => {
    input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", cancelable: true }))
    await tick()
  }
  type("/cmp")
  await enter()
  expect(input.value).toBe("/compact ")
  expect(command).not.toHaveBeenCalled()
  expect(send).not.toHaveBeenCalled()
  await enter()
  expect(command).toHaveBeenCalledOnce()
  type("/code-review project")
  await enter()
  type("/unknown path")
  await enter()
  expect(command).toHaveBeenCalledOnce()
  expect(send).toHaveBeenCalledTimes(2)
})
