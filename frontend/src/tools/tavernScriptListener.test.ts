// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const service = vi.hoisted(() => ({
  TavernShelf: vi.fn(),
  TavernChat: vi.fn(),
  TavernPersonas: vi.fn(async () => ({ personas: [], defaultPersonaId: "" })),
  TavernSendOnly: vi.fn(),
  TavernChatScripts: vi.fn(),
  TavernRunSentScript: vi.fn(),
  TavernListenScript: vi.fn(),
  TavernCloseScriptListener: vi.fn(async (_id: string) => {}),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("./live2d", () => ({ live2d: () => undefined }))

const room = { id: "room", user: "Guest", messages: [], updatedAt: 1 }
const script = { source: "global", name: "Counter", content: "<b>listener</b>", digest: "one", sentAvailable: true }
const first = { retained: true, result: { echoes: ["1"], changed: true }, chat: { ...room, updatedAt: 2 } }
const q = <E extends HTMLElement = HTMLElement>(selector: string) => document.querySelector<E>(selector)!
const dialog = () => q<HTMLDialogElement>("dialog")
const banner = () => q(".tavern-listener")
const tick = () => vi.advanceTimersByTimeAsync(0)
const keep = () => q<HTMLInputElement>(".tavern-listener-keep")
const draft = () => q<HTMLTextAreaElement>("[aria-label=酒馆消息]")
const button = (text: string) => [...document.querySelectorAll("button")].find(el => el.textContent === text)!
async function click(selector: string) {
  q(selector).click()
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
  const root = document.createElement("section")
  document.body.replaceChildren(root)
  service.TavernShelf.mockResolvedValue([{ card: { id: "card", name: "Bird" }, chats: [room] }])
  service.TavernChat.mockResolvedValue(room)
  dispose = tavern.mount(root, {} as ToolContext)
  await tick()
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

async function send(digest: string, continueAs?: string) {
  service.TavernSendOnly.mockResolvedValueOnce({
    ...room,
    scriptSent: "private-" + digest,
    scriptContinuation: continueAs,
    messages: [{ role: "user", content: "<i>" + digest + '</i> password="sample-only"' }],
    branches: [{ node: 1, choices: [] }],
  })
  service.TavernChatScripts.mockResolvedValue({ scripts: [{ ...script, digest }] })
  draft().value = digest
  button("只发台词").click()
  await tick()
}
async function review() {
  await click(".tavern-scripts-open")
  await click(".tavern-script-sent")
  expect(keep().checked).toBe(false)
  expect(dialog().textContent).not.toContain("private-")
  expect(dialog().querySelector("b,i")).toBeNull()
}
async function start() {
  await send("one")
  await review()
  expect(dialog().textContent).toContain("处理后保留监听")
  await click(".tavern-listener-keep")
  expect(dialog().textContent).toContain("先前读取的消息")
  expect(service.TavernListenScript).not.toHaveBeenCalled()
  await click(".tavern-script-confirm")
  const id = service.TavernListenScript.mock.calls[0][3]
  expect(service.TavernListenScript).toHaveBeenCalledExactlyOnceWith(
    "card",
    "room",
    "one",
    id,
    "",
    "private-one",
    false,
  )
  return id
}

it("reviews every new receipt, refreshes the display without reopening, and retires the last listener", async () => {
  service.TavernListenScript.mockResolvedValueOnce(first).mockResolvedValueOnce({
    result: { echoes: ["2"], changed: false, input: "proposal" },
    retained: false,
  })
  const id = await start()
  dialog().close()
  expect(banner().hidden).toBe(false)
  expect(banner().textContent).toContain("Counter")
  expect(service.TavernChat).toHaveBeenCalledOnce()
  await send("two", "two")
  expect(service.TavernListenScript).toHaveBeenCalledOnce()
  draft().value = "unsent"
  await review()
  expect(dialog().textContent).toContain("沿用上次监听")
  await click(".tavern-listener-keep")
  expect(dialog().textContent).toContain("仅触发一次已保留的 MESSAGE_SENT")
  expect(q(".tavern-script-reply").textContent).toBe('<i>two</i> password="••••••"')
  expect(q(".tavern-script-source").textContent).toBe(script.content)
  button("取消").click()
  await tick()
  expect(service.TavernListenScript).toHaveBeenCalledOnce()
  await click(".tavern-script-sent")
  await click(".tavern-listener-keep")
  const confirm = q(".tavern-script-confirm")
  confirm.click()
  confirm.click()
  await tick()
  expect(service.TavernListenScript).toHaveBeenCalledTimes(2)
  expect(service.TavernListenScript).toHaveBeenLastCalledWith("card", "room", "two", id, "", "private-two", true)
  expect(service.TavernRunSentScript).not.toHaveBeenCalled()
  expect(banner().hidden).toBe(true)
  expect(dialog().textContent).toContain("已释放脚本")
  expect(q(".tavern-script-echo").textContent).toBe("2")
  expect(draft().value).toBe("unsent")
})

it.each(["button", "page", "hidden", "skip", "dispose", "restart"])("releases a retained listener on %s", async op => {
  service.TavernListenScript.mockResolvedValueOnce(first)
  const id = await start()
  dialog().close()
  if (op === "button") await click(".tavern-listener-stop")
  if (op === "page") window.dispatchEvent(new Event("pagehide"))
  if (op === "hidden") {
    const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
    document.dispatchEvent(new Event("visibilitychange"))
    hidden.mockRestore()
  }
  if (op === "skip") await send("other")
  if (op === "dispose") dispose?.()
  if (op === "restart") {
    await send("two", "two")
    await review()
    service.TavernRunSentScript.mockResolvedValueOnce({ echoes: [], changed: false })
    await click(".tavern-script-confirm")
    expect(service.TavernRunSentScript).toHaveBeenCalledOnce()
  }
  expect(service.TavernCloseScriptListener).toHaveBeenCalledExactlyOnceWith(id)
  expect(service.TavernListenScript).toHaveBeenCalledOnce()
  expect(banner().hidden).toBe(true)
})

it("cannot resume a closed request from a late successful reply", async () => {
  let resolve!: (value: unknown) => void
  const cancel = vi.fn()
  service.TavernListenScript.mockReturnValueOnce(Object.assign(new Promise(r => (resolve = r)), { cancel }))
  const id = await start()
  dialog().close()
  expect(service.TavernCloseScriptListener).toHaveBeenCalledExactlyOnceWith(id)
  expect(cancel).toHaveBeenCalledOnce()
  resolve(first)
  await tick()
  expect(service.TavernCloseScriptListener).toHaveBeenCalledTimes(2)
  expect(banner().hidden).toBe(true)
  await click(".tavern-scripts-open")
  expect(q(".tavern-script-sent")).toBeNull()
})
