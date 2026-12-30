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
  TavernGroupSend: vi.fn(),
  TavernGroupSendWithListener: vi.fn(),
  TavernGroupRegenerate: vi.fn(),
  TavernListenScripts: vi.fn(),
  TavernChatScripts: vi.fn(),
  TavernRunSentScript: vi.fn(),
  TavernListenScript: vi.fn(),
  TavernCloseScriptListener: vi.fn(async (_id: string) => {}),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => () => {} }, System: { IsMobile: () => false } }))
vi.mock("./live2d", () => ({ live2d: () => undefined }))

const room = { id: "room", user: "Guest", messages: [], updatedAt: 1 }
const script = {
  source: "global",
  name: "Counter",
  content: "<b>listener</b>",
  digest: "one",
  sentAvailable: true,
}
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
async function start(auto = false) {
  await send("one")
  await review()
  expect(dialog().textContent).toContain("处理后保留监听")
  await click(".tavern-listener-keep")
  expect(dialog().textContent).toContain("先前读取的消息")
  const automatic = q<HTMLInputElement>(".tavern-listener-auto")
  expect(automatic.checked).toBe(false)
  if (auto) {
    await click(".tavern-listener-auto")
    expect(dialog().textContent).toContain("自动读取本分支后续可见消息原文")
    expect(q(".tavern-script-confirm").textContent).toBe("允许并开启自动监听")
  }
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

it("automatically processes only consecutive receipts after opt-in and never fills a draft without review", async () => {
  service.TavernListenScript.mockResolvedValueOnce(first)
    .mockResolvedValueOnce({
      retained: true,
      result: { echoes: ["<em>second</em>"], input: "try again", changed: false },
    })
    .mockResolvedValueOnce({ retained: false, result: { echoes: ["last"], changed: false } })
  const id = await start(true)
  dialog().close()
  expect(banner().textContent).toContain("自动监听中")
  await send("two", "two")
  expect(service.TavernListenScript).toHaveBeenLastCalledWith("card", "room", "two", id, "", "private-two", true)
  expect(draft().value).toBe("")
  draft().value = "my note"
  await click(".tavern-listener-result")
  expect(q(".tavern-script-echo").textContent).toBe("<em>second</em>")
  expect(q(".tavern-script-echo em")).toBeNull()
  expect(q(".tavern-script-apply").textContent).toBe("替换现有草稿")
  expect(draft().value).toBe("my note")
  await click(".tavern-script-apply")
  expect(draft().value).toBe("try again")
  await send("three", "three")
  expect(service.TavernListenScript).toHaveBeenLastCalledWith(
    "card",
    "room",
    "three",
    id,
    "",
    "private-three",
    true,
  )
  expect(banner().textContent).toContain("已释放脚本")
  await click(".tavern-listener-result")
  expect(q(".tavern-script-echo").textContent).toBe("last")
  dialog().close()
  await send("four", "four")
  expect(service.TavernListenScript).toHaveBeenCalledTimes(3)
  expect(banner().hidden).toBe(true)
})

it("forwards one generated reply with its own receipt and shows the committed script changes", async () => {
  const saved = {
    ...room,
    messages: [{ role: "assistant", content: "answer" }],
    branches: [{ node: 1, choices: [] }],
  }
  service.TavernListenScript.mockResolvedValueOnce(first).mockResolvedValueOnce({
    retained: true,
    result: { changed: true },
    chat: { ...saved, messages: [{ role: "assistant", content: "updated" }] },
  })
  service.TavernSend.mockResolvedValueOnce({ ...saved, scriptReply: "receipt", scriptContinuation: "next" })
  const id = await start(true)
  dialog().close()
  q<HTMLInputElement>(".tavern-channel input[type=url]").value = "http://localhost"
  q<HTMLInputElement>("input[placeholder='模型名称']").value = "local"
  draft().value = "question"
  button("发送").click()
  await tick()
  expect(service.TavernSend).toHaveBeenCalledOnce()
  expect(service.TavernListenScript).toHaveBeenLastCalledWith("card", "room", "next", id, "receipt", "", true)
  expect(q(".tavern-bubble").textContent).toContain("updated")
  expect(draft().value).toBe("")
  expect(banner().hidden).toBe(false)
  await click(".tavern-listener-result")
  expect(dialog().textContent).toContain("已保存局部变量")
  expect(service.TavernListenScript).toHaveBeenCalledTimes(2)
})

it("clears automatic consent when retention is unchecked", async () => {
  await send("one")
  await review()
  await click(".tavern-listener-keep")
  await click(".tavern-listener-auto")
  await click(".tavern-listener-keep")
  await click(".tavern-listener-keep")
  expect(q<HTMLInputElement>(".tavern-listener-auto").checked).toBe(false)
  expect(q(".tavern-script-confirm").textContent).toBe("允许并运行一次")
})

it.each(["background", "gap", "failure", "stop"])(
  "keeps the saved message and drops automatic consent on %s",
  async op => {
    service.TavernListenScript.mockResolvedValueOnce(first)
    const id = await start(true)
    dialog().close()
    const cancel = vi.fn()
    let finish!: (v: typeof first) => void
    if (op === "background")
      service.TavernListenScript.mockReturnValueOnce(
        Object.assign(
          new Promise(resolve => {
            finish = resolve
          }),
          { cancel },
        ),
      )
    if (op === "failure") service.TavernListenScript.mockRejectedValueOnce(new Error("tavern/script-stale"))
    if (op === "stop") await click(".tavern-listener-stop")
    await send("two", op === "gap" ? undefined : "two")
    if (op === "background") {
      window.dispatchEvent(new Event("pagehide"))
      expect(cancel).toHaveBeenCalledOnce()
      finish(first)
      await tick()
    }
    expect(service.TavernCloseScriptListener).toHaveBeenCalledExactlyOnceWith(id)
    expect(banner().hidden).toBe(true)
    expect(q(".tavern-bubble.mine").textContent).toContain("two")
    if (op === "failure") expect(q("#notice").textContent).toContain("脚本已变更")
    expect(draft().value).toBe("")
    await send("three", "three")
    expect(service.TavernListenScript).toHaveBeenCalledTimes(op === "failure" || op === "background" ? 2 : 1)
  },
)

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

it.each(["button", "page", "hidden", "skip", "dispose", "restart"])(
  "releases a retained listener on %s",
  async op => {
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
  },
)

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

const groupChat = {
  ...room,
  group: { title: "Crew", activation: "listOrder", members: [{ characterId: "card", modelRole: "main" }] },
  messages: [{ role: "assistant", content: "Opening" }],
  branches: [{ node: 1, speaker: "Bird", speakerId: "card", choices: [] }],
}
const answered = {
  ...groupChat,
  messages: [...groupChat.messages, { role: "user", content: "line" }, { role: "assistant", content: "saved" }],
  branches: [...groupChat.branches, { node: 2, choices: [] }, { node: 3, speaker: "Bird", choices: [] }],
}
const latest = { retained: true, result: { echoes: ["latest"], input: "review me", changed: true } }

async function startGroup(automatic = true, multi = false) {
  service.TavernChat.mockResolvedValueOnce({ ...groupChat, messages: [], branches: [] })
  q("[aria-label=选择酒馆对话]").dispatchEvent(new Event("change"))
  await tick()
  q<HTMLInputElement>(".tavern-channel input[type=url]").value = "http://localhost"
  q<HTMLInputElement>("input[placeholder='模型名称']").value = "local"
  service.TavernGroupSend.mockResolvedValueOnce({ ...groupChat, scriptReply: "first" })
  button("下一轮").click()
  await tick()
  expect(service.TavernGroupSend).toHaveBeenCalledOnce()
  service.TavernGroupSend.mockClear()
  const source = { ...script, sentAvailable: false, replyAvailable: true }
  const scripts = [source]
  if (multi) scripts.push({ ...source, name: "Map", digest: "two", source: "preset" })
  service.TavernChatScripts.mockResolvedValue({ scripts })
  await click(".tavern-scripts-open")
  if (multi) {
    for (const box of document.querySelectorAll<HTMLInputElement>(".tavern-script-select")) box.click()
    await click(".tavern-script-group-review")
    service.TavernListenScripts.mockResolvedValueOnce({ results: [latest, latest], chat: groupChat })
  } else {
    await click(".tavern-script-receive")
    service.TavernListenScript.mockResolvedValueOnce({ ...latest, chat: groupChat })
  }
  expect(keep().checked).toBe(false)
  await click(".tavern-listener-keep")
  expect(q<HTMLInputElement>(".tavern-listener-auto").checked).toBe(false)
  if (automatic) await click(".tavern-listener-auto")
  expect(dialog().textContent?.includes("每位成员的回复")).toBe(automatic)
  expect(service.TavernGroupSendWithListener).not.toHaveBeenCalled()
  await click(".tavern-script-confirm")
  dialog().close()
  return (multi ? service.TavernListenScripts : service.TavernListenScript).mock.calls[0][3]
}

async function generateGroup() {
  draft().value = "line"
  button("发送").click()
  await tick()
}

it("uses the reviewed listener for the whole group turn and never redelivers the last reply", async () => {
  const id = await startGroup()
  service.TavernGroupSendWithListener.mockResolvedValueOnce({ chat: answered, results: [latest] })
  q<HTMLSelectElement>("[aria-label=本轮发言角色]").value = "card"
  await generateGroup()
  expect(service.TavernGroupSendWithListener).toHaveBeenCalledExactlyOnceWith(
    "card",
    "room",
    "line",
    "card",
    expect.any(String),
    id,
    { endpoint: "http://localhost", model: "local", key: "" },
    { endpoint: "", model: "", key: "" },
  )
  expect(service.TavernGroupSend).not.toHaveBeenCalled()
  expect(service.TavernListenScript).toHaveBeenCalledOnce()
  expect(document.body.textContent).toContain("saved")
  expect(draft().value).toBe("")
  await click(".tavern-listener-result")
  expect(q(".tavern-script-echo").textContent).toBe("latest")
  expect(draft().value).toBe("")
  await click(".tavern-script-apply")
  expect(draft().value).toBe("review me")
  service.TavernGroupSendWithListener.mockResolvedValueOnce({ chat: answered, results: [] })
  button("下一轮").click()
  await tick()
  expect(service.TavernGroupSendWithListener.mock.calls[1][2]).toBe("")
  expect(service.TavernGroupSendWithListener.mock.calls[1][5]).toBe(id)
  expect(banner().hidden).toBe(true)
  expect(draft().value).toBe("review me")
  service.TavernGroupSend.mockResolvedValueOnce(answered)
  await generateGroup()
  expect(service.TavernGroupSend).toHaveBeenCalledOnce()
})

it("keeps source labels for each group script through partial failure and listener retirement", async () => {
  await startGroup(true, true)
  service.TavernGroupSendWithListener.mockResolvedValueOnce({
    chat: answered,
    results: [
      { retained: false, error: "tavern/script-failed", result: { changed: false } },
      { retained: true, skipped: true, result: { changed: false } },
    ],
  })
  await generateGroup()
  expect(q("#notice").textContent).toContain("部分脚本未完成")
  expect(banner().textContent).toContain("当前预设 · Map")
  expect(banner().textContent).not.toContain("Counter")
  await click(".tavern-listener-result")
  const entries = [...dialog().querySelectorAll(".tavern-script-result")]
  expect(entries[0].textContent).toContain("全局脚本 · Counter")
  expect(entries[1].textContent).toContain("当前预设 · Map")
  expect(entries[1].textContent).toContain("未监听本次事件")
  dialog().close()
  service.TavernGroupSendWithListener.mockResolvedValueOnce({
    chat: answered,
    results: [{ ...latest, retained: false }],
  })
  await generateGroup()
  expect(banner().textContent).toContain("已释放脚本")
  await click(".tavern-listener-result")
  expect(q(".tavern-script-result").textContent).toContain("当前预设 · Map")
  expect(q(".tavern-script-echo").textContent).toBe("latest")
  expect(service.TavernListenScripts).toHaveBeenCalledOnce()
})

it.each(["manual", "reopen", "hidden", "regenerate"])("does not attach a group listener on %s", async op => {
  await startGroup(op !== "manual")
  service.TavernGroupSend.mockResolvedValueOnce(answered)
  if (op === "reopen") {
    service.TavernChat.mockResolvedValueOnce({ ...groupChat })
    q("[aria-label=选择酒馆对话]").dispatchEvent(new Event("change"))
    await tick()
  }
  if (op === "regenerate") {
    service.TavernGroupRegenerate.mockResolvedValueOnce(answered)
    button("重新生成").click()
    await tick()
    expect(service.TavernGroupRegenerate).toHaveBeenCalledOnce()
  } else {
    const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(op === "hidden")
    await generateGroup()
    hidden.mockRestore()
    expect(service.TavernGroupSend).toHaveBeenCalledOnce()
  }
  expect(service.TavernGroupSendWithListener).not.toHaveBeenCalled()
  expect(service.TavernListenScript).toHaveBeenCalledOnce()
})

it.each(["background", "freeze", "stop", "dispose"])("revokes late group script results on %s", async op => {
  const id = await startGroup()
  let finish!: (value: unknown) => void
  const cancel = vi.fn()
  service.TavernGroupSendWithListener.mockReturnValueOnce(
    Object.assign(
      new Promise(r => {
        finish = r
      }),
      { cancel },
    ),
  )
  await generateGroup()
  expect(service.TavernGroupSendWithListener).toHaveBeenCalledOnce()
  if (op === "stop") await click(".tavern-listener-stop")
  if (op === "dispose") dispose?.()
  if (op === "freeze") document.dispatchEvent(new Event("freeze"))
  if (op === "background") {
    const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
    document.dispatchEvent(new Event("visibilitychange"))
    hidden.mockRestore()
  }
  expect(service.TavernCloseScriptListener).toHaveBeenCalledExactlyOnceWith(id)
  expect(cancel).toHaveBeenCalledTimes(op === "dispose" ? 1 : 0)
  finish({ chat: answered, results: [{ ...latest, error: "tavern/script-failed" }] })
  await tick()
  expect(banner().hidden).toBe(true)
  expect(q("#notice").textContent).not.toContain("部分脚本未完成")
  expect(draft().value).not.toBe("review me")
  if (op !== "dispose") {
    expect(document.body.textContent).toContain("saved")
    expect(draft().value).toBe("")
  }
})

it("stops group delivery immediately and reads back the saved turn after model cancellation", async () => {
  const id = await startGroup()
  let reject!: (error: Error) => void
  let finish!: () => void
  const cancel = vi.fn(() => {
    reject(new Error("cancelled"))
    return new Promise<void>(done => {
      finish = done
    })
  })
  service.TavernGroupSendWithListener.mockReturnValueOnce(
    Object.assign(
      new Promise((_, fail) => {
        reject = fail
      }),
      { cancel },
    ),
  )
  await generateGroup()
  service.TavernChat.mockClear().mockResolvedValueOnce(answered)
  button("停止生成").click()
  expect(service.TavernCloseScriptListener).toHaveBeenCalledExactlyOnceWith(id)
  expect(cancel).toHaveBeenCalledOnce()
  await tick()
  expect(service.TavernChat).not.toHaveBeenCalled()
  finish()
  await tick()
  expect(service.TavernChat).toHaveBeenCalledExactlyOnceWith("card", "room")
  expect(service.TavernCloseScriptListener).toHaveBeenCalledTimes(1)
  expect(document.body.textContent).toContain("saved")
  expect(draft().value).toBe("")
  expect(banner().hidden).toBe(true)
})
