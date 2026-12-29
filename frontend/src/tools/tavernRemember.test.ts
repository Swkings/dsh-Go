// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage, languages, tr } from "../i18n"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const service = vi.hoisted(() => ({
  Live2D: vi.fn(),
  TavernShelf: vi.fn(),
  TavernPersonas: vi.fn(),
  TavernChat: vi.fn(),
  TavernRemember: vi.fn(),
  TavernSetRemember: vi.fn(),
  TavernDecideRemember: vi.fn(),
  TavernSetDirectorMemory: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("@wailsio/runtime", () => ({ Events: {}, System: { IsMobile: () => false } }))

const read = service.TavernRemember
const set = service.TavernSetRemember
const decide = service.TavernDecideRemember
const q = <T extends HTMLElement = HTMLButtonElement>(css: string) => document.querySelector<T>(css)!
const tick = () => vi.advanceTimersByTimeAsync(0)
function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => {
    resolve = done
  })
  return { promise, resolve }
}
const click = async (name: string) => {
  q(".tavern-remember-" + name).click()
  await tick()
}
const first = { id: "proposal-A", source: 3, text: "<img> private-fact", keywords: ["harbor", "<script>"] }
const second = { ...first, id: "proposal-B", source: 7, text: "private-second" }
const initial = { revision: "r1", enabled: true, proposals: [first, second], facts: [] }
const accepted = { revision: "r2", enabled: true, proposals: [second], facts: [first] }
const empty = { revision: "r3", enabled: false, proposals: [], facts: [] }
let dispose: ReturnType<typeof tavern.mount>
const dialog = () => q<HTMLDialogElement>("dialog.tavern-remember")
const toggle = () => q<HTMLInputElement>(".tavern-remember-toggle")
const openButton = () => q(".tavern-remember-open")
const switchChat = async () => {
  const picker = q<HTMLSelectElement>('select[aria-label="选择酒馆对话"]')
  picker.value = "other"
  picker.dispatchEvent(new Event("change"))
  await tick()
}
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
beforeEach(async () => {
  vi.resetAllMocks()
  vi.useFakeTimers()
  service.Live2D.mockResolvedValue({ installed: false })
  service.TavernPersonas.mockResolvedValue({ personas: [], defaultPersonaId: "" })
  service.TavernShelf.mockResolvedValue([
    {
      card: { id: "pine", name: "Pine" },
      chats: [
        { id: "room", updatedAt: 2 },
        { id: "other", updatedAt: 1 },
      ],
    },
  ])
  service.TavernChat.mockImplementation(async (_card, id) => ({
    id,
    user: "Guest",
    messages: [],
    rememberPending: id === "room" ? 2 : 0,
  }))
  read.mockResolvedValue(initial)
  document.body.innerHTML = "<section id='root'></section><div id='notice'></div>"
  dispose = tavern.mount(q("#root"), {} as ToolContext)
  await tick()
})
afterEach(async () => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
  await applyLanguage("zh")
})

it("reads bodies only on demand and verifies a single accepted proposal against the displayed reply", async () => {
  expect(read).not.toHaveBeenCalled()
  expect(openButton().textContent).toBe("记忆提案 · 待确认 2")
  const draft = q<HTMLTextAreaElement>("#root textarea")
  draft.value = "unsent"
  await click("open")
  expect(read).toHaveBeenCalledWith("pine", "room")
  expect(dialog().textContent).toContain("来源消息 · 节点 3")
  expect(dialog().textContent).toContain("<img> private-fact")
  expect(dialog().querySelector("img,script")).toBeNull()
  expect(dialog().textContent).not.toContain(first.id)
  expect(decide).not.toHaveBeenCalled()
  read.mockResolvedValueOnce(accepted)
  const accept = q(".tavern-remember-accept")
  accept.click()
  accept.click()
  await tick()
  expect(decide).toHaveBeenCalledExactlyOnceWith("pine", "room", "proposal-A", "accept", "r1")
  expect(read).toHaveBeenCalledTimes(2)
  expect(openButton().textContent).toBe("记忆提案 · 待确认 1")
  expect(q(".tavern-remember-forget")).toBeTruthy()
  read.mockResolvedValueOnce({ ...accepted, revision: "r3", proposals: [] })
  await click("reject")
  expect(decide).toHaveBeenLastCalledWith("pine", "room", "proposal-B", "reject", "r2")
  expect(openButton().textContent).toBe("记忆提案")
  await click("forget")
  expect(decide).toHaveBeenCalledTimes(2)
  expect(dialog().textContent).toContain("删除这条记忆？")
  q(".tavern-remember-review button").click()
  expect(q(".tavern-remember-confirm")).toBeNull()
  await click("forget")
  read.mockResolvedValueOnce({ ...empty, enabled: true, revision: "r4" })
  await click("confirm")
  expect(decide).toHaveBeenLastCalledWith("pine", "room", "proposal-A", "forget", "r3")
  expect(dialog().textContent).not.toContain("private")
  expect(service.TavernSetDirectorMemory).not.toHaveBeenCalled()
  expect(draft.value).toBe("unsent")
})

it("requires fresh consent and warns before discarding across branches while keeping accepted facts", async () => {
  read.mockResolvedValueOnce(empty)
  await click("open")
  expect(dialog().textContent).toContain("DeepSeek")
  expect(dialog().textContent).toContain("单独设置")
  await click("toggle")
  expect(toggle().checked).toBe(false)
  expect(set).not.toHaveBeenCalled()
  read.mockResolvedValueOnce(accepted)
  await click("confirm")
  expect(set).toHaveBeenCalledWith("pine", "room", true, "r3")
  expect(toggle().checked).toBe(true)
  await click("toggle")
  expect(set).toHaveBeenCalledTimes(1)
  expect(dialog().textContent).toContain("所有分支的待确认提案")
  expect(q(".tavern-remember-accept").disabled).toBe(true)
  read.mockResolvedValueOnce({ ...empty, revision: "r4", facts: [first] })
  await click("confirm")
  expect(set).toHaveBeenLastCalledWith("pine", "room", false, "r2")
  expect(toggle().checked).toBe(false)
  expect(q(".tavern-remember-forget")).toBeTruthy()
  expect(openButton().textContent).toBe("记忆提案")
  expect(service.TavernSetDirectorMemory).not.toHaveBeenCalled()
})

it("requires exact readback, retries only the read, and never echoes transport data", async () => {
  await click("open")
  read.mockResolvedValueOnce({ ...accepted, facts: [{ ...first, text: "wrong copy" }] })
  await click("accept")
  expect(dialog().textContent).toContain("暂时无法核对更改")
  expect(dialog().textContent).not.toContain("wrong copy")
  expect(q(".tavern-remember-accept")).toBeNull()
  await click("refresh")
  expect(decide).toHaveBeenCalledTimes(1)
  decide.mockRejectedValueOnce(new Error("tavern/remember-stale"))
  read.mockResolvedValueOnce({ ...initial, revision: "r3", proposals: [second] })
  await click("reject")
  expect(dialog().textContent).toContain("提案或对话已变化")
  read.mockRejectedValueOnce(new Error("private-path"))
  await click("refresh")
  expect(dialog().textContent).not.toContain("private")
  await click("refresh")
  decide.mockRejectedValueOnce(new Error("lost reply"))
  read.mockResolvedValueOnce(accepted)
  await click("accept")
  expect(decide).toHaveBeenCalledTimes(3)
  expect(q(".tavern-remember-forget")).toBeTruthy()
  expect(dialog().textContent).not.toContain("lost reply")
})

it("does not allow acceptance when text or keywords were masked", async () => {
  const secret = crypto.randomUUID()
  read.mockResolvedValueOnce({
    ...initial,
    proposals: [
      { ...first, text: "password=" + secret },
      { ...second, keywords: ["token=" + secret] },
    ],
  })
  await click("open")
  expect(dialog().textContent).not.toContain(secret)
  expect(dialog().querySelectorAll(".tavern-remember-accept:disabled")).toHaveLength(2)
  expect(dialog().querySelectorAll(".tavern-remember-reject:enabled")).toHaveLength(2)
})

it("discards a late read after switching chats and stops detached actions", async () => {
  const late = deferred<typeof initial>()
  read.mockReturnValueOnce(late.promise)
  await click("open")
  const view = dialog()
  await switchChat()
  late.resolve(initial)
  await tick()
  expect(view.textContent).not.toContain("private")
  expect(document.body.textContent).not.toContain("private")
  expect(openButton().textContent).toBe("记忆提案")
  await click("open")
  const next = dialog()
  const old = q(".tavern-remember-reject")
  next.close()
  old.click()
  expect(next.textContent).not.toContain("private")
  expect(decide).not.toHaveBeenCalled()
})

it("does not fetch private content after closing during a write", async () => {
  const late = deferred<void>()
  decide.mockReturnValueOnce(late.promise)
  await click("open")
  await click("accept")
  dialog().close()
  service.TavernChat.mockResolvedValueOnce({ id: "room", user: "Guest", messages: [], rememberPending: 1 })
  late.resolve()
  await tick()
  expect(read).toHaveBeenCalledOnce()
  expect(service.TavernChat).toHaveBeenCalledTimes(2)
  expect(openButton().textContent).toBe("记忆提案 · 待确认 1")
  expect(document.body.textContent).not.toContain("private")
})

it("renders the current catalog for collection and per-item decisions", async () => {
  for (const code of Object.keys(languages)) {
    await applyLanguage(code)
    await click("open")
    expect(dialog().textContent).toContain(tr("为本对话收集记忆提案"))
    expect(q(".tavern-remember-accept").textContent).toBe(tr("确认记住"))
    await click("toggle")
    expect(q(".tavern-remember-confirm").textContent).toBe(tr("关闭并丢弃"))
    dialog().close()
  }
})
