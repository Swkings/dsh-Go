// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { RollEntry, RollPanel } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { applyLanguage, languages, tr } from "../i18n"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"
import { tavernError } from "./tavernError"

const service = vi.hoisted(() => ({
  Live2D: vi.fn(),
  TavernShelf: vi.fn(),
  TavernPersonas: vi.fn(),
  TavernChat: vi.fn(),
  TavernRolls: vi.fn(),
  TavernSetRolls: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("@wailsio/runtime", () => ({ Events: {}, System: { IsMobile: () => false } }))

const read = service.TavernRolls
const set = service.TavernSetRolls
const q = <T extends HTMLElement = HTMLButtonElement>(css: string) => document.querySelector<T>(css)!
const dialog = () => q<HTMLDialogElement>("dialog.tavern-rolls")
const toggle = () => q<HTMLInputElement>(".tavern-rolls-toggle")
const tick = () => vi.advanceTimersByTimeAsync(0)
const click = async (name: string) => {
  q(".tavern-rolls-" + name).click()
  await tick()
}
function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => (resolve = done))
  return { promise, resolve }
}
const off: RollPanel = {
  enabled: false,
  revision: "off-revision",
  protected: false,
  receiptsUnavailable: false,
  receipts: [],
}
const first: RollEntry = {
  source: 3,
  status: "committed",
  label: "<img> Lookout",
  dice: "2d6+1",
  values: [4, 2],
  modifier: 1,
  total: 7,
  target: 7,
  pass: true,
  code: "",
}
const on: RollPanel = { ...off, enabled: true, revision: "on-revision", receipts: [first] }
let dispose: ReturnType<typeof tavern.mount>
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
  service.TavernChat.mockImplementation(async (_card, id) => ({ id, user: "Guest", messages: [] }))
  read.mockResolvedValue(off)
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

it("requires deliberate chat-wide authorization and revokes with the current revision without disturbing the draft", async () => {
  expect(read).not.toHaveBeenCalled()
  const draft = q<HTMLTextAreaElement>("#root textarea")
  draft.value = "unsent"
  await click("open")
  expect(read).toHaveBeenCalledExactlyOnceWith("pine", "room")
  expect(toggle().checked).toBe(false)
  expect(dialog().textContent).toContain("DeepSeek 关闭思考、未使用前缀续写且主持卡和发言卡均允许")
  expect(dialog().textContent).toContain("已有回执会保留")
  await click("toggle")
  expect(dialog().textContent).toContain("授权适用于本对话的所有分支")
  expect(dialog().textContent).toContain("最多追加 3 次模型请求，可能产生额外费用")
  expect(toggle().disabled).toBe(true)
  expect(toggle().checked).toBe(false)
  const cancelled = q(".tavern-rolls-confirm")
  q(".tavern-rolls-review button").click()
  cancelled.click()
  expect(set).not.toHaveBeenCalled()
  await click("toggle")
  read.mockResolvedValueOnce(on)
  const yes = q(".tavern-rolls-confirm")
  yes.click()
  yes.click()
  await tick()
  expect(set).toHaveBeenCalledExactlyOnceWith("pine", "room", true, off.revision)
  expect(toggle().checked).toBe(true)
  expect(dialog().textContent).toContain("Lookout")
  await click("toggle")
  expect(set).toHaveBeenLastCalledWith("pine", "room", false, on.revision)
  expect(toggle().checked).toBe(false)
  expect(document.body.textContent).not.toContain("Lookout")
  expect(read).toHaveBeenCalledTimes(3)
  expect(draft.value).toBe("unsent")
})

it("renders the adopted faces, signed modifier, totals and verdicts without rerolling or exposing raw rejection data", async () => {
  const secret = crypto.randomUUID()
  read.mockResolvedValueOnce({
    ...on,
    receipts: [
      first,
      {
        ...first,
        label: "token=" + secret,
        dice: "d6-2",
        values: [1],
        modifier: -2,
        total: -1,
        target: 0,
        pass: false,
      },
      {
        ...first,
        label: "<dsh-note>private</dsh-note>",
        dice: "d20",
        values: [14],
        modifier: 0,
        total: 14,
        target: null,
        pass: null,
      },
      {
        ...first,
        source: 9,
        status: "rejected",
        code: "invalid_arguments",
        label: "private",
        dice: "private-dice",
      },
      { ...first, source: 9, status: "rejected", code: "private-code", label: "private" },
    ],
  })
  await click("open")
  const items = dialog().querySelectorAll(".tavern-rolls-item")
  expect(items).toHaveLength(5)
  expect(items[0].textContent).toContain("来源消息 · 节点 3")
  expect(items[0].textContent).toContain("<img> Lookout")
  expect(items[0].textContent).toContain("2d6+1 掷出 7")
  expect(items[0].textContent).toContain("4 + 2 + 1")
  expect(items[0].textContent).toContain("目标 7，成功")
  expect(items[1].textContent).toContain("1 − 2")
  expect(items[1].textContent).toContain("目标 0，未通过")
  expect(items[2].textContent).toContain("d20 掷出 14")
  expect(items[2].querySelector(".tavern-rolls-working, .tavern-rolls-verdict")).toBeNull()
  expect(items[3].textContent).toContain("参数无效，未掷骰")
  expect(items[4].textContent).toContain("未掷骰")
  expect(dialog().querySelector("img,script")).toBeNull()
  expect(dialog().textContent).not.toContain(secret)
  expect(dialog().textContent).not.toContain("private")
  expect(dialog().textContent).not.toContain(on.revision)
  expect(set).not.toHaveBeenCalled()
})

it("distinguishes empty receipts from protected or disabled branches and always permits revocation", async () => {
  read.mockResolvedValueOnce({ ...off, receipts: [first] })
  await click("open")
  expect(dialog().textContent).not.toContain("Lookout")
  read.mockResolvedValueOnce({ ...on, receipts: null })
  await click("refresh")
  expect(dialog().textContent).toContain("当前分支暂无掷骰回执")
  read.mockResolvedValueOnce({ ...on, protected: true })
  await click("refresh")
  expect(dialog().textContent).toContain("当前分支受保护")
  expect(dialog().textContent).not.toContain("Lookout")
  expect(toggle().disabled).toBe(false)
  read.mockResolvedValueOnce({ ...off, protected: true })
  await click("toggle")
  expect(toggle().disabled).toBe(true)
  expect(toggle().checked).toBe(false)
  expect(document.activeElement).toBe(q(".tavern-rolls-refresh"))
  await click("toggle")
  expect(q(".tavern-rolls-confirm")).toBeNull()
  read.mockResolvedValueOnce({ ...on, receiptsUnavailable: true })
  await click("refresh")
  expect(dialog().textContent).toContain("无法读取掷骰回执")
  expect(dialog().textContent).not.toContain("Lookout")
  await click("toggle")
  expect(set.mock.calls).toEqual([
    ["pine", "room", false, on.revision],
    ["pine", "room", false, on.revision],
  ])
})

it("uses readback for a lost response, never retries writes and rejects stale or mismatched readback", async () => {
  await click("open")
  await click("toggle")
  set.mockRejectedValueOnce(new Error("private-transport"))
  read.mockResolvedValueOnce(on)
  await click("confirm")
  expect(toggle().checked).toBe(true)
  expect(dialog().textContent).not.toContain("private")
  set.mockRejectedValueOnce(new Error("tavern/roll-stale"))
  await click("toggle")
  expect(dialog().textContent).toContain("对话或掷骰授权已变化")
  expect(toggle()).toBeNull()
  await click("refresh")
  expect(set).toHaveBeenCalledTimes(2)
  for (const next of [
    { ...on, revision: off.revision },
    { ...off, revision: "next" },
  ]) {
    await click("toggle")
    read.mockResolvedValueOnce(next)
    await click("confirm")
    expect(dialog().textContent).toContain("暂时无法核对更改")
    expect(dialog().textContent).not.toContain("Lookout")
    await click("refresh")
  }
  expect(set).toHaveBeenCalledTimes(4)
})

it("only displays known errors and requires a revision before showing controls", async () => {
  read.mockRejectedValueOnce(new Error("private-transport"))
  await click("open")
  expect(dialog().textContent).not.toContain("private")
  expect(toggle()).toBeNull()
  read.mockResolvedValueOnce({ ...on, revision: "" })
  await click("refresh")
  expect(dialog().textContent).not.toContain("Lookout")
  expect(toggle()).toBeNull()
  await click("refresh")
  set.mockRejectedValueOnce(new Error("tavern/chat-busy"))
  await click("toggle")
  await click("confirm")
  expect(dialog().textContent).toContain("会话正在处理另一项操作")
  await click("refresh")
  await click("toggle")
  read.mockRejectedValueOnce(new Error("private-path"))
  await click("confirm")
  expect(dialog().textContent).not.toContain("private-path")
  expect(dialog().textContent).toContain("暂时无法核对更改")
})

it("drops late branch reads on session changes and cannot reuse a detached permission prompt", async () => {
  await click("open")
  await click("toggle")
  const confirm = q(".tavern-rolls-confirm")
  const late = deferred<RollPanel>()
  read.mockReturnValueOnce(late.promise)
  await click("refresh")
  expect(q(".tavern-rolls-refresh").disabled).toBe(true)
  const stale = dialog()
  const picker = q<HTMLSelectElement>('select[aria-label="选择酒馆对话"]')
  picker.value = "other"
  picker.dispatchEvent(new Event("change"))
  await tick()
  late.resolve(on)
  await tick()
  expect(stale.textContent).not.toContain("Lookout")
  await click("open")
  confirm.click()
  expect(read).toHaveBeenLastCalledWith("pine", "other")
  expect(set).not.toHaveBeenCalled()
  expect(document.body.textContent).not.toContain("Lookout")
})

it("does not fetch receipts after closing the manager during a write", async () => {
  const late = deferred<void>()
  set.mockReturnValueOnce(late.promise)
  await click("open")
  await click("toggle")
  await click("confirm")
  dialog().close()
  late.resolve()
  await tick()
  expect(read).toHaveBeenCalledOnce()
})

it("uses all six locales for the warning, records and model errors", async () => {
  for (const code of Object.keys(languages)) {
    await applyLanguage(code)
    await click("open")
    expect(dialog().getAttribute("aria-label")).toBe(tr("掷骰"))
    await click("toggle")
    expect(q(".tavern-rolls-confirm").textContent).toBe(tr("确认授权掷骰"))
    expect(q(".tavern-rolls-review").textContent).toContain("3")
    read.mockResolvedValueOnce(on)
    await click("confirm")
    expect(dialog().textContent).toContain(tr("{0} 掷出 {1}", first.dice, first.total))
    expect(dialog().textContent).toContain(tr("目标 {0}，成功", first.target))
    expect(tavernError("tavern/roll-conflict")).toBe(tr("掷骰请求与已有记录冲突，已停止生成。"))
    expect(tavernError("tavern/roll-unresolved")).toBe(tr("无法确认掷骰结果，已停止生成。请先核对对话。"))
    expect(tavernError("tavern/roll-unavailable")).toBe(tr("当前分支无法使用掷骰。"))
    expect(tavernError("tavern/roll-budget")).toBe(tr("掷骰已达到本轮请求上限，已停止生成。"))
    expect(tavernError("tavern/roll-protocol")).toBe(tr("无法完整回传本批工具调用，已停止生成。"))
    dialog().close()
  }
})
