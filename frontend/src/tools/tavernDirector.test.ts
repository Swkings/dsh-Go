// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const service = vi.hoisted(() => ({
  TavernShelf: vi.fn(),
  TavernPersonas: vi.fn(async () => ({ personas: [], defaultPersonaId: "" })),
  TavernChat: vi.fn(),
  TavernSend: vi.fn(),
  TavernRegenerate: vi.fn(),
  TavernDirector: vi.fn(),
  TavernSetDirector: vi.fn(),
  TavernRunDirector: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("./live2d", () => ({ live2d: () => undefined }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => vi.fn() } }))

const room = {
  id: "room",
  user: "User",
  directorEnabled: false,
  messages: [{ role: "assistant", content: "Opening" }],
  branches: [{ node: 1, choices: [] }],
}
const idle = { enabled: false, every: 3, running: false, stale: false, updatedAt: 0 }
const success = {
  ...idle,
  updatedAt: 4000,
  output: {
    beat: "<img>the meeting",
    notes: "<script>private</script>",
    suggestions: ["  Listen  ", "Speak", "Wait"].map(text => ({ text, risk: "Delay" })),
  },
}
const primary = { endpoint: "https://main.invalid", model: "primary", key: "" }
const secondary = { endpoint: "https://helper.invalid", model: "secondary", key: "" }
const q = <T extends HTMLElement = HTMLInputElement>(selector: string) => document.querySelector<T>(selector)!
const draft = () => q<HTMLTextAreaElement>("textarea")
const auto = () => q("[aria-label=自动导演]")
const every = () => q("[aria-label=每隔几轮生成]")
const panel = () => q<HTMLDialogElement>("dialog")
const button = (label: string) => [...document.querySelectorAll("button")].find(b => b.textContent === label)!
const tick = () => vi.advanceTimersByTimeAsync(0)
function helper() {
  q("[aria-label=辅助模型名称]").value = secondary.model
  q("[aria-label=辅助模型地址]").value = secondary.endpoint
}
async function open() {
  q(".tavern-director-open").click()
  await tick()
}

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
  vi.useFakeTimers()
  service.TavernShelf.mockResolvedValue(
    ["a", "b"].map(id => ({ card: { id, name: id }, chats: [{ id: "room", updatedAt: 1 }] })),
  )
  service.TavernChat.mockResolvedValue(room)
  service.TavernDirector.mockResolvedValue(idle)
  service.TavernSetDirector.mockImplementation(async (_card, _id, enabled, every) => ({ ...idle, enabled, every }))
  service.TavernRunDirector.mockResolvedValue(success)
  const root = document.createElement("section")
  document.body.replaceChildren(root)
  dispose = tavern.mount(root, {} as ToolContext)
  await tick()
  q("input[type=url]").value = primary.endpoint
  q("[aria-label=模型名称]").value = primary.model
  draft().value = " Draft  "
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

it("notifies before manual use, falls back to main, keeps notes private and appends just the suggestion", async () => {
  expect(service.TavernDirector).not.toHaveBeenCalled()
  await open()
  expect(service.TavernDirector).toHaveBeenCalledExactlyOnceWith("a", "room")
  expect(panel().textContent).toContain("最近 12 条可见消息")
  expect(panel().textContent).toContain("可能产生费用")
  expect(panel().textContent).toContain("私密笔记")
  expect(panel().textContent).toContain(primary.model)
  expect(service.TavernRunDirector).not.toHaveBeenCalled()
  button("生成建议").click()
  await tick()
  expect(service.TavernRunDirector).toHaveBeenCalledExactlyOnceWith("a", "room", primary)
  expect(panel().querySelectorAll(".tavern-suggestion")).toHaveLength(3)
  expect(q(".tavern-suggestion small").textContent).toContain("Delay")
  expect(q<HTMLDetailsElement>("dialog details").open).toBe(false)
  expect(q("dialog details p").textContent).toBe(success.output.notes)
  expect(q(".tavern-beat").textContent).toBe(success.output.beat)
  expect(q("dialog img, dialog script")).toBeNull()
  q(".tavern-suggestion").click()
  expect(panel()).toBeNull()
  expect(draft().value).toBe(" Draft  \nListen")
  expect(document.activeElement).toBe(draft())
  expect(draft().selectionStart).toEqual(draft().value.length)
  expect(service.TavernSend).not.toHaveBeenCalled()
  expect(service.TavernSetDirector).not.toHaveBeenCalled()
})

it("validates whole turns, rereads changes, and passes helper credentials only for the current character", async () => {
  helper()
  const key = q(".tavern-helper input[type=password]")
  key.value = crypto.randomUUID()
  await open()
  expect(every().value).toBe("3")
  expect(panel().textContent).not.toContain(key.value)
  for (const value of ["0", "2.5", "1001", ""]) {
    every().value = value
    button("保存频率").click()
  }
  expect(service.TavernSetDirector).not.toHaveBeenCalled()
  every().value = "1"
  button("保存频率").click()
  await tick()
  expect(service.TavernSetDirector).toHaveBeenCalledExactlyOnceWith("a", "room", false, 1)
  service.TavernChat.mockResolvedValue({ ...room, directorEnabled: true })
  every().value = "1000"
  auto().click()
  await tick()
  expect(service.TavernSetDirector).toHaveBeenLastCalledWith("a", "room", true, 1000)
  expect(q(".tavern-director-open").textContent).toContain("自动")
  expect(service.TavernChat).toHaveBeenCalledTimes(3)
  expect(draft().value).toBe(" Draft  ")
  expect(service.TavernRunDirector).not.toHaveBeenCalled()
  button("生成建议").click()
  await tick()
  expect(service.TavernRunDirector).toHaveBeenCalledExactlyOnceWith("a", "room", { ...secondary, key: key.value })
  panel().close()
  service.TavernSend.mockResolvedValue({ ...room, directorEnabled: true })
  button("发送").click()
  await tick()
  expect(service.TavernSend).toHaveBeenCalledExactlyOnceWith(
    "a",
    "room",
    " Draft  ",
    expect.any(String),
    primary,
    { ...secondary, key: key.value },
  )
  service.TavernRegenerate.mockResolvedValue({ ...room, directorEnabled: true })
  button("重新生成").click()
  await tick()
  expect(service.TavernRegenerate).toHaveBeenCalledExactlyOnceWith("a", "room", 1, expect.any(String), primary, {
    ...secondary,
    key: key.value,
  })
  const cards = q<HTMLSelectElement>("[aria-label=选择角色]")
  cards.value = "b"
  cards.dispatchEvent(new Event("change"))
  await tick()
  expect(q("[aria-label=辅助模型名称]").value + q("[aria-label=辅助模型地址]").value + key.value).toBe("")
  await open()
  button("生成建议").click()
  expect(service.TavernRunDirector).toHaveBeenLastCalledWith("b", "room", primary)
})

it("keeps the last success readable on failure but withholds suggestions for an earlier branch", async () => {
  service.TavernDirector.mockResolvedValue({ ...success, stale: true })
  service.TavernRunDirector.mockRejectedValue(new Error("tavern/director-protected"))
  await open()
  button("生成建议").click()
  await tick()
  expect(panel().textContent).toContain("受保护")
  expect(panel().textContent).toContain("仅供参考")
  expect(panel().textContent).toContain(success.output.beat)
  expect(panel().textContent).toContain(success.output.notes)
  expect(q(".tavern-suggestion")).toBeNull()
  expect(button("生成建议").disabled).toBe(false)
})

it("polls only while an automatic run is active and the panel stays open", async () => {
  const running = { ...idle, enabled: true, running: true }
  service.TavernDirector.mockResolvedValueOnce(running).mockResolvedValue({
    ...success,
    enabled: true,
    failure: "tavern/invalid-director-output",
  })
  await open()
  expect(auto().disabled).toBe(false)
  expect(button("生成建议").disabled).toBe(true)
  await vi.advanceTimersByTimeAsync(4000)
  expect(service.TavernDirector).toHaveBeenCalledTimes(2)
  expect(panel().textContent).toContain("返回的格式无效")
  expect(q(".tavern-suggestion")).not.toBeNull()
  panel().close()
  service.TavernDirector.mockResolvedValue(running)
  await open()
  panel().close()
  await vi.advanceTimersByTimeAsync(2000)
  expect(service.TavernDirector).toHaveBeenCalledTimes(3)
})

it("ignores a late poll after switching auto off", async () => {
  const running = { ...idle, enabled: true, running: true }
  let finish!: (value: typeof running) => void
  service.TavernDirector.mockResolvedValueOnce(running).mockReturnValueOnce(
    new Promise(resolve => (finish = resolve)),
  )
  await open()
  await vi.advanceTimersByTimeAsync(1000)
  auto().click()
  await tick()
  expect(service.TavernSetDirector).toHaveBeenCalledExactlyOnceWith("a", "room", false, 3)
  finish(running)
  await vi.advanceTimersByTimeAsync(2000)
  expect(auto().checked).toBe(false)
  expect(service.TavernDirector).toHaveBeenCalledTimes(2)
})

it.each(["stop", "close"])("cancels a manual request once on %s without changing the draft", async mode => {
  let reject!: (error: Error) => void
  const cancel = vi.fn(() => reject(new Error("cancelled")))
  service.TavernRunDirector.mockReturnValue(Object.assign(new Promise((_, fail) => (reject = fail)), { cancel }))
  await open()
  button("生成建议").click()
  expect(auto().disabled).toBe(true)
  if (mode === "stop") {
    q("dialog .primary + button").click()
    await tick()
    expect(q("dialog [role=status]").textContent).toBe("已停止生成")
    expect(button("生成建议").disabled).toBe(false)
  }
  panel().close()
  await tick()
  expect(cancel).toHaveBeenCalledOnce()
  expect(draft().value).toBe(" Draft  ")
  expect(service.TavernDirector).toHaveBeenCalledTimes(mode === "stop" ? 2 : 1)
})
