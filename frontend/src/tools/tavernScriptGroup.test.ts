// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const service = vi.hoisted(() => ({
  TavernShelf: vi.fn(),
  TavernChat: vi.fn(),
  TavernPersonas: vi.fn(async () => ({ personas: [], defaultPersonaId: "" })),
  TavernSendOnly: vi.fn(),
  TavernSend: vi.fn(),
  TavernChatScripts: vi.fn(),
  TavernRunSentScript: vi.fn(),
  TavernRunReplyScript: vi.fn(),
  TavernListenScript: vi.fn(),
  TavernListenScripts: vi.fn(),
  TavernCooperateScripts: vi.fn(),
  TavernShareScriptEvents: vi.fn(),
  TavernCloseScriptListener: vi.fn(async (_id: string) => {}),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, System: { IsMobile: () => false } }))
vi.mock("./live2d", () => ({ live2d: () => undefined }))

const room = { id: "room", user: "Guest", messages: [], updatedAt: 1 }
const order = ["global", "preset", "character"]
const digests = (turn: string) => order.map(source => source + "-" + turn)
const ok = (digest: string, retained = false) => ({
  digest,
  retained,
  result: { echoes: ["<i>" + digest + "</i>"], input: "draft " + digest, changed: false },
})
const failed = (digest: string) => ({
  digest,
  retained: false,
  result: { echoes: [], changed: false },
  error: "tavern/script-failed",
})
const q = <E extends HTMLElement = HTMLElement>(selector: string) => document.querySelector<E>(selector)!
const checks = () => [...document.querySelectorAll<HTMLInputElement>(".tavern-script-entry .tavern-script-select")]
const dialog = () => q<HTMLDialogElement>("dialog")
const draft = () => q<HTMLTextAreaElement>("[aria-label=酒馆消息]")
const keep = () => q<HTMLInputElement>(".tavern-listener-keep")
const cooperate = () => q<HTMLInputElement>(".tavern-listener-cooperate")
const share = () => q<HTMLInputElement>(".tavern-listener-share-events")
const sources = () => [...dialog().querySelectorAll(".tavern-script-source")].map(el => el.textContent)
const button = (label: string) => [...document.querySelectorAll("button")].find(b => b.textContent === label)!
const tick = () => vi.advanceTimersByTimeAsync(0)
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
  const notice = document.createElement("p")
  notice.id = "notice"
  document.body.replaceChildren(root, notice)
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

async function send(turn: string, continuations?: string[], reply = false) {
  const receipt = "private-" + turn
  const saved = {
    ...room,
    scriptContinuations: continuations,
    messages: [{ role: reply ? "assistant" : "user", content: "<u>" + turn + "</u>" }],
    branches: [{ node: 1, choices: [] }],
  }
  if (reply) {
    service.TavernSend.mockResolvedValueOnce({ ...saved, scriptReply: receipt })
    q<HTMLInputElement>(".tavern-channel input[type=url]").value = "http://localhost"
    q<HTMLInputElement>("input[placeholder='模型名称']").value = "local"
  } else service.TavernSendOnly.mockResolvedValueOnce({ ...saved, scriptSent: receipt })
  draft().value = turn
  button(reply ? "发送" : "只发台词").click()
  await tick()
}

function catalog(turn: string, count = 3, reply = false) {
  const scripts = Array.from({ length: count }, (_, i) => {
    const source = order[Math.min(i, 2)]
    const name = i < 3 ? source : "extra" + i
    return {
      source,
      id: i < 3 ? "same-id" : name,
      name,
      content: "<b>" + name + "</b>",
      digest: name + "-" + turn,
      sentAvailable: !reply,
      replyAvailable: reply,
    }
  })
  const other = {
    ...scripts[0],
    name: "other",
    id: "other",
    digest: "other",
    replyAvailable: !reply,
    sentAvailable: reply,
  }
  service.TavernChatScripts.mockResolvedValue({ scripts: [...scripts, other] })
}

async function review(reply = false) {
  await send("one", undefined, reply)
  catalog("one", 3, reply)
  await click(".tavern-scripts-open")
  expect(checks()).toHaveLength(3)
  for (const i of [2, 1, 0]) checks()[i].click()
  await click(".tavern-script-group-review")
  expect(sources()).toEqual(order.map(source => "<b>" + source + "</b>"))
  expect(dialog().querySelector("b,u")).toBeNull()
  expect(dialog().textContent).not.toContain("private-one")
  expect(keep().checked).toBe(false)
  expect(cooperate().checked).toBe(false)
  expect(share().closest("label")!.hidden).toBe(true)
  expect(share().disabled).toBe(true)
  expect(service.TavernListenScripts).not.toHaveBeenCalled()
  expect(service.TavernCooperateScripts).not.toHaveBeenCalled()
  expect(service.TavernShareScriptEvents).not.toHaveBeenCalled()
}

it.each([false, true])(
  "reviews all eligible sources in catalog order and consumes one receipt, reply=%s",
  async reply => {
    await review(reply)
    draft().value = "unsent"
    const [a, b, c] = digests("one")
    service.TavernListenScripts.mockResolvedValueOnce({ results: [ok(a, true), failed(b), ok(c)] })
    const confirm = q(".tavern-script-confirm")
    confirm.click()
    confirm.click()
    await tick()
    expect(service.TavernListenScripts).toHaveBeenCalledExactlyOnceWith(
      "card",
      "room",
      [a, b, c],
      expect.any(String),
      reply ? "private-one" : "",
      reply ? "" : "private-one",
      false,
    )
    expect(service.TavernListenScript).not.toHaveBeenCalled()
    expect(service.TavernCooperateScripts).not.toHaveBeenCalled()
    expect(service.TavernShareScriptEvents).not.toHaveBeenCalled()
    expect(service.TavernRunSentScript).not.toHaveBeenCalled()
    expect(service.TavernRunReplyScript).not.toHaveBeenCalled()
    expect(service.TavernCloseScriptListener).toHaveBeenCalledWith(service.TavernListenScripts.mock.calls[0][3])
    expect(q(".tavern-listener").hidden).toBe(true)
    const results = dialog().querySelectorAll(".tavern-script-result")
    expect(results).toHaveLength(3)
    expect(results[0].querySelector(".tavern-script-echo")!.textContent).toBe("<i>" + a + "</i>")
    expect(results[1].querySelector(".problem")!.textContent).toContain("脚本运行失败")
    expect(results[1].querySelector(".tavern-script-apply")).toBeNull()
    expect(results[2].querySelector(".tavern-script-input")!.textContent).toBe("draft " + c)
    expect(dialog().querySelector(".tavern-script-echo i")).toBeNull()
    expect(draft().value).toBe("unsent")
    results[2].querySelector<HTMLButtonElement>(".tavern-script-apply")!.click()
    expect(draft().value).toBe("draft " + c)
    await click(".tavern-scripts-open")
    expect(checks()).toHaveLength(0)
  },
)

it.each([
  { reply: false, sharing: false },
  { reply: true, sharing: false },
  { reply: false, sharing: true },
  { reply: true, sharing: true },
])("authorizes cooperation only for this receipt, reply=$reply sharing=$sharing", async ({ reply, sharing }) => {
  await review(reply)
  const automatic = q<HTMLInputElement>(".tavern-listener-auto")
  keep().click()
  automatic.click()
  expect(automatic.checked).toBe(true)
  cooperate().click()
  expect(keep().disabled).toBe(true)
  expect(keep().checked || automatic.checked).toBe(false)
  expect(automatic.closest("label")!.hidden).toBe(true)
  const scope = share().closest("label")!
  expect(scope.hidden).toBe(false)
  expect(scope.textContent).toContain("仅所选脚本可在本组内互发自定义事件")
  expect(scope.textContent).toContain("参数以 JSON 副本传递")
  expect(scope.textContent).toContain("各脚本仍监听同一次原生消息事件")
  expect(scope.textContent).toContain("自定义广播不能触发其他脚本的原生消息、按钮或生命周期事件")
  expect(scope.textContent).toContain("整组更改一起回滚")
  expect(share().checked).toBe(false)
  share().click()
  expect(share().checked).toBe(true)
  cooperate().click()
  expect(scope.hidden).toBe(true)
  expect(share().checked).toBe(false)
  expect(keep().disabled).toBe(false)
  expect(keep().checked || automatic.checked).toBe(false)
  expect(dialog().textContent).toContain("按列表顺序")
  cooperate().click()
  expect(share().checked).toBe(false)
  if (sharing) share().click()
  const digest = digests("one")
  expect([...dialog().querySelectorAll(".tavern-script-digest")].map(el => el.textContent)).toEqual(
    digest.map(d => "内容摘要 · " + d),
  )
  expect(dialog().textContent).toContain("每个脚本都必须监听 " + (reply ? "MESSAGE_RECEIVED" : "MESSAGE_SENT"))
  expect(dialog().textContent).toContain("调整监听顺序并读取其他脚本尚未提交的局部变量")
  expect(dialog().textContent).toContain("整组结果都会丢弃，不能重试。不会授权处理后续消息")
  expect(service.TavernCooperateScripts).not.toHaveBeenCalled()
  expect(service.TavernShareScriptEvents).not.toHaveBeenCalled()
  draft().value = "unsent"
  const run = sharing ? service.TavernShareScriptEvents : service.TavernCooperateScripts
  const other = sharing ? service.TavernCooperateScripts : service.TavernShareScriptEvents
  run.mockResolvedValueOnce({
    results: digest.map(d => ok(d)),
    chat: { ...room, messages: [{ role: "assistant", content: "saved" }] },
  })
  const confirm = q(".tavern-script-confirm")
  expect(confirm.textContent).toBe(sharing ? "允许本次协同并共享自定义事件" : "允许协同处理一次")
  confirm.click()
  confirm.click()
  await tick()
  expect(run).toHaveBeenCalledExactlyOnceWith(
    "card",
    "room",
    digest,
    expect.any(String),
    reply ? "private-one" : "",
    reply ? "" : "private-one",
  )
  expect(service.TavernListenScripts).not.toHaveBeenCalled()
  expect(q(".tavern-listener").hidden).toBe(true)
  expect(q(".tavern-bubble").textContent).toContain("saved")
  expect(dialog().querySelectorAll(".tavern-script-apply")).toHaveLength(3)
  expect(draft().value).toBe("unsent")
  dialog().close()
  await send("two", digests("two"))
  expect(run).toHaveBeenCalledOnce()
  expect(other).not.toHaveBeenCalled()
  expect(service.TavernListenScripts).not.toHaveBeenCalled()
  catalog("two")
  await click(".tavern-scripts-open")
  expect(q(".tavern-script-group-resume")).toBeNull()
  checks()[0].click()
  checks()[1].click()
  await click(".tavern-script-group-review")
  expect(cooperate().checked).toBe(false)
  cooperate().click()
  expect(share().checked).toBe(false)
})

it("clears event sharing when the review is replaced or reopened for the same message", async () => {
  await review()
  cooperate().click()
  share().click()
  const old = q(".tavern-script-confirm")
  button("取消").click()
  checks()[0].click()
  await click(".tavern-script-group-review")
  old.click()
  expect(sources()).toHaveLength(2)
  cooperate().click()
  expect(share().checked).toBe(false)
  share().click()
  dialog().close()
  await click(".tavern-scripts-open")
  checks()[1].click()
  checks()[2].click()
  await click(".tavern-script-group-review")
  cooperate().click()
  expect(share().checked).toBe(false)
  expect(service.TavernShareScriptEvents).not.toHaveBeenCalled()
})

it.each([false, true])("discards the entire group on a missing listener, sharing=%s", async sharing => {
  await review()
  cooperate().click()
  if (sharing) share().click()
  draft().value = "unsent"
  const run = sharing ? service.TavernShareScriptEvents : service.TavernCooperateScripts
  run.mockRejectedValueOnce(new Error("tavern/script-no-sent-listener"))
  await click(".tavern-script-confirm")
  expect(dialog().querySelector(".problem")!.textContent).toContain("未监听 MESSAGE_SENT")
  expect(dialog().querySelector(".tavern-script-result")).toBeNull()
  expect(q(".tavern-listener").hidden).toBe(true)
  expect(draft().value).toBe("unsent")
  button("刷新").click()
  await tick()
  expect(checks()).toHaveLength(0)
  expect(run).toHaveBeenCalledOnce()
  expect(service.TavernListenScripts).not.toHaveBeenCalled()
})

it.each([
  { event: "blur", sharing: false },
  { event: "pagehide", sharing: false },
  { event: "close", sharing: false },
  { event: "blur", sharing: true },
  { event: "pagehide", sharing: true },
  { event: "close", sharing: true },
])("revokes cooperation on $event and ignores a late response, sharing=$sharing", async ({ event, sharing }) => {
  await review()
  cooperate().click()
  if (sharing) share().click()
  draft().value = "unsent"
  let finish!: (value: unknown) => void
  const cancel = vi.fn()
  const run = sharing ? service.TavernShareScriptEvents : service.TavernCooperateScripts
  run.mockReturnValueOnce(Object.assign(new Promise(resolve => (finish = resolve)), { cancel }))
  await click(".tavern-script-confirm")
  const id = run.mock.calls[0][3]
  if (event === "close") dialog().close()
  else window.dispatchEvent(new Event(event))
  expect(cancel).toHaveBeenCalledOnce()
  expect(service.TavernCloseScriptListener).toHaveBeenCalledWith(id)
  finish({ results: digests("one").map(d => ok(d)), chat: room })
  await tick()
  expect(q(".tavern-bubble.mine").textContent).toContain("one")
  expect(q(".tavern-script-result")).toBeNull()
  expect(q(".tavern-listener").hidden).toBe(true)
  expect(draft().value).toBe("unsent")
  if (event !== "close") expect(dialog().textContent).toContain("已取消")
})

it("limits the selection to four and cancels review without running anything", async () => {
  await send("one")
  catalog("one", 1)
  await click(".tavern-scripts-open")
  expect(q(".tavern-script-sent")).toBeTruthy()
  expect(checks()).toHaveLength(0)
  await click(".tavern-script-sent")
  expect(cooperate()).toBeNull()
  expect(share()).toBeNull()
  dialog().close()
  catalog("one", 5)
  await click(".tavern-scripts-open")
  expect(checks()).toHaveLength(5)
  checks()[0].click()
  q(".tavern-script-group-review")?.click()
  expect(sources()).toHaveLength(0)
  for (const i of [1, 2, 3]) checks()[i].click()
  expect(checks()[4].disabled).toBe(true)
  checks()[0].click()
  expect(checks()[4].disabled).toBe(false)
  checks()[4].click()
  await click(".tavern-script-group-review")
  expect(sources()).toHaveLength(4)
  cooperate().click()
  const confirm = q(".tavern-script-confirm")
  button("取消").click()
  confirm.click()
  await tick()
  expect(checks()).toHaveLength(5)
  expect(service.TavernListenScripts).not.toHaveBeenCalled()
  expect(service.TavernCooperateScripts).not.toHaveBeenCalled()
})

async function retain(auto = false, both = auto) {
  const [a, b, c] = digests("one")
  service.TavernListenScripts.mockResolvedValueOnce({ results: [ok(a, true), failed(b), ok(c, both)] })
  await review()
  await click(".tavern-listener-keep")
  expect(q<HTMLInputElement>(".tavern-listener-auto").checked).toBe(false)
  if (auto) await click(".tavern-listener-auto")
  expect(service.TavernListenScripts).not.toHaveBeenCalled()
  await click(".tavern-script-confirm")
  const id = service.TavernListenScripts.mock.calls[0][3]
  expect(id).toBeTruthy()
  dialog().close()
  return id
}

it("requires renewed consent for the single remaining member of a manual group", async () => {
  const id = await retain()
  await send("two", ["global-two"])
  catalog("two", 1)
  await click(".tavern-scripts-open")
  await click(".tavern-script-group-resume")
  expect(keep().checked).toBe(true)
  expect(share()).toBeNull()
  expect(sources()).toEqual(["<b>global</b>"])
  expect(service.TavernListenScripts).toHaveBeenCalledOnce()
  service.TavernListenScripts.mockResolvedValueOnce({ results: [ok("global-two")] })
  await click(".tavern-script-confirm")
  expect(service.TavernListenScripts).toHaveBeenLastCalledWith(
    "card",
    "room",
    ["global-two"],
    id,
    "",
    "private-two",
    true,
  )
  expect(q(".tavern-listener").hidden).toBe(true)
})

it("starts a one-off run instead of reusing the group when retention is unchecked", async () => {
  const id = await retain(false, true)
  const next = ["global-two", "character-two"]
  await send("two", next)
  catalog("two")
  await click(".tavern-scripts-open")
  await click(".tavern-script-group-resume")
  expect(sources()).toEqual(["<b>global</b>", "<b>character</b>"])
  expect(cooperate()).toBeNull()
  await click(".tavern-listener-auto")
  await click(".tavern-listener-keep")
  expect(q<HTMLInputElement>(".tavern-listener-auto").checked).toBe(false)
  expect(cooperate()).toBeNull()
  expect(share()).toBeNull()
  expect(service.TavernListenScripts).toHaveBeenCalledOnce()
  service.TavernListenScripts.mockResolvedValueOnce({ results: next.map(digest => ok(digest)) })
  await click(".tavern-script-confirm")
  expect(service.TavernListenScripts).toHaveBeenLastCalledWith(
    "card",
    "room",
    next,
    expect.any(String),
    "",
    "private-two",
    false,
  )
  expect(service.TavernListenScripts.mock.lastCall![3]).not.toBe(id)
  expect(q(".tavern-listener").hidden).toBe(true)
})

it("automatically advances retained members only, with a fresh reply and an independent draft decision", async () => {
  const id = await retain(true)
  const next = ["global-two", "character-two"]
  const updated = {
    ...room,
    messages: [{ role: "assistant", content: "updated" }],
    branches: [{ node: 1, choices: [] }],
  }
  service.TavernListenScripts.mockResolvedValueOnce({ results: [ok(next[0], true), ok(next[1])], chat: updated })
  await send("two", next, true)
  expect(service.TavernListenScripts).toHaveBeenLastCalledWith("card", "room", next, id, "private-two", "", true)
  expect(q(".tavern-bubble").textContent).toContain("updated")
  expect(draft().value).toBe("")
  await click(".tavern-listener-result")
  expect(dialog().querySelectorAll(".tavern-script-apply")).toHaveLength(2)
  const titles = dialog().querySelectorAll(".tavern-script-result strong:first-child")
  expect(titles[0].textContent).toContain("global")
  expect(titles[1].textContent).toContain("character")
  dialog().close()
  service.TavernListenScripts.mockResolvedValueOnce({ results: [ok("global-three")] })
  await send("three", ["global-three"])
  expect(service.TavernListenScripts).toHaveBeenLastCalledWith(
    "card",
    "room",
    ["global-three"],
    id,
    "",
    "private-three",
    true,
  )
  await send("four", ["global-four"])
  expect(service.TavernListenScripts).toHaveBeenCalledTimes(3)
})

it("keeps a skipped member through an unrelated event and stops on a missing continuation", async () => {
  const id = await retain(true)
  const skipped = { digest: "global-two", retained: true, skipped: true, result: { changed: false } }
  service.TavernListenScripts.mockResolvedValueOnce({ results: [skipped, failed("character-two")] })
  await send("two", ["global-two", "character-two"], true)
  await click(".tavern-listener-result")
  const results = dialog().querySelectorAll(".tavern-script-result")
  expect(results[0].querySelector(".problem")).toBeNull()
  expect(results[1].querySelector(".problem")!.textContent).toContain("脚本运行失败")
  expect(dialog().querySelector(".tavern-script-apply")).toBeNull()
  dialog().close()
  service.TavernListenScripts.mockResolvedValueOnce({ results: [ok("global-three", true)] })
  await send("three", ["global-three"])
  expect(service.TavernListenScripts).toHaveBeenLastCalledWith(
    "card",
    "room",
    ["global-three"],
    id,
    "",
    "private-three",
    true,
  )
  await send("four")
  expect(service.TavernCloseScriptListener).toHaveBeenCalledWith(id)
  await send("five", ["global-five"])
  expect(service.TavernListenScripts).toHaveBeenCalledTimes(3)
})

it("cancels a pending automatic group on page hide and ignores its late chat and draft", async () => {
  const id = await retain(true)
  let finish!: (value: unknown) => void
  const cancel = vi.fn()
  service.TavernListenScripts.mockReturnValueOnce(
    Object.assign(new Promise(resolve => (finish = resolve)), { cancel }),
  )
  await send("two", ["global-two", "character-two"])
  window.dispatchEvent(new Event("pagehide"))
  expect(cancel).toHaveBeenCalledOnce()
  expect(service.TavernCloseScriptListener).toHaveBeenCalledWith(id)
  finish({ results: [ok("global-two", true), ok("character-two", true)], chat: room })
  await tick()
  expect(q(".tavern-bubble.mine").textContent).toContain("two")
  expect(q(".tavern-listener").hidden).toBe(true)
  expect(draft().value).toBe("")
  await send("three", ["global-three", "character-three"])
  expect(service.TavernListenScripts).toHaveBeenCalledTimes(2)
})
