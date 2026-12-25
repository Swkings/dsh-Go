// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const bridge = vi.hoisted(() => ({
  Live2D: vi.fn(),
  TavernShelf: vi.fn(),
  TavernPersonas: vi.fn(async () => ({ personas: [], defaultPersonaId: "" })),
  TavernChat: vi.fn(),
  TavernNewGroup: vi.fn(),
  TavernSetGroup: vi.fn(),
  TavernGroupSend: vi.fn(),
  TavernGroupRegenerate: vi.fn(),
  TavernDirector: vi.fn(),
  TavernRunDirector: vi.fn(),
}))
const listen = vi.hoisted(() => vi.fn())
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => bridge)
vi.mock("../api", () => ({ api: {} }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: listen }, System: { IsMobile: () => false } }))

const host = { characterId: "a", modelRole: "main", talkativeness: 0.3, muted: false }
const guest = { characterId: "b", modelRole: "helper", talkativeness: 0.7, muted: true }
const group = {
  title: "Night",
  activation: "listOrder",
  members: [host, guest],
  maxSpeakersPerTurn: 3,
  allowSelfResponses: false,
}
const room = {
  id: "room",
  user: "Sam",
  title: "Night",
  group,
  messages: [{ role: "assistant", content: "Opening" }],
  branches: [{ node: 1, speaker: "Bell", speakerId: "b", choices: [] }],
}
const complete = {
  ...room,
  messages: [...room.messages, { role: "user", content: "Hello" }, { role: "assistant", content: "Answer" }],
  branches: [...room.branches, { node: 2, speaker: "Sam" }, { node: 3, speaker: "Anna", speakerId: "a" }],
}
const shelf = [
  {
    card: { id: "a", name: "Anna", talkativeness: 0.3 },
    chats: [
      { id: "room", updatedAt: 1, groupTitle: "Night" },
      { id: "other", updatedAt: 1, groupTitle: "Day" },
    ],
  },
  { card: { id: "b", name: "Bell", talkativeness: 0.7 }, chats: [] },
]

let dispose: ReturnType<typeof tavern.mount>
const off = vi.fn()
const q = <T extends HTMLElement = HTMLInputElement>(selector: string) => document.querySelector<T>(selector)!
const draft = () => q<HTMLTextAreaElement>("textarea")
const speaker = () => q<HTMLSelectElement>("[aria-label=本轮发言角色]")
const button = (text: string, parent = "body") =>
  [...q(parent).querySelectorAll("button")].find(b => b.textContent === text)!
const click = (text: string, parent = "body") => button(text, parent).click()
function connection() {
  q("input[placeholder=模型名称]").value = "primary"
  q("input[type=url]").value = "https://primary.invalid"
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
beforeEach(() => {
  vi.resetAllMocks()
  listen.mockReturnValue(off)
  bridge.TavernShelf.mockResolvedValue(shelf)
  bridge.TavernChat.mockResolvedValue(room)
  const root = document.createElement("section")
  document.body.replaceChildren(root)
  dispose = tavern.mount(root, {} as ToolContext)
  return vi.waitFor(() => expect(q(".markdown")?.textContent).toContain("Opening"))
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
})

it("creates with card defaults and ordered roles, edits an empty roster while retaining the host and draft", async () => {
  const sessions = q<HTMLSelectElement>("[aria-label=选择酒馆对话]")
  expect([...sessions.options].map(o => o.text)).toEqual(["群聊 · Night", "群聊 · Day"])
  bridge.TavernNewGroup.mockResolvedValue(room)
  click("新建群聊")
  const activation = q<HTMLSelectElement>("dialog > label select")
  expect([...activation.options].map(o => o.value)).toEqual([
    "natural",
    "listOrder",
    "randomPool",
    "manual",
    "director",
  ])
  activation.value = "randomPool"
  q("dialog [aria-label=群名]").value = "Dawn"
  q("dialog [aria-label=每轮最多发言人数]").value = "2"
  q("dialog [aria-label=加入成员开场白]").click()
  q("dialog [aria-label=允许角色接着自己说]").click()
  click("添加成员", "dialog")
  q("dialog [aria-label='上移 Bell']").click()
  const talk = q("dialog [aria-label='Bell 的话量']")
  expect(talk.value).toBe("70")
  talk.value = "85"
  talk.dispatchEvent(new Event("input"))
  q("dialog [aria-label=成员静音]").click()
  const model = q<HTMLSelectElement>("dialog [aria-label='Bell 的模型']")
  expect(model.value).toBe("helper")
  expect(q("dialog [aria-label='Anna 的模型']").value).toBe("main")
  model.value = "main"
  model.dispatchEvent(new Event("change"))
  click("新建群聊", "dialog")
  await vi.waitFor(() => expect(bridge.TavernChat).toHaveBeenCalledTimes(2))
  expect(bridge.TavernNewGroup).toHaveBeenCalledExactlyOnceWith(
    "a",
    "",
    {
      title: "Dawn",
      activation: "randomPool",
      maxSpeakersPerTurn: 2,
      allowSelfResponses: true,
      members: [{ ...guest, modelRole: "main", talkativeness: 0.85 }, host],
    },
    false,
  )
  draft().value = "Unsent"
  click("群聊设置")
  expect(q("[aria-label=加入成员开场白]")).toBeNull()
  q("dialog [aria-label='移除 Anna']").click()
  q("dialog [aria-label='移除 Bell']").click()
  bridge.TavernSetGroup.mockResolvedValue({ ...room, group: { ...group, members: [] } })
  click("保存", "dialog")
  await vi.waitFor(() => expect(speaker().options.length).toBe(1))
  expect(bridge.TavernSetGroup).toHaveBeenCalledExactlyOnceWith("a", "room", { ...group, members: [] })
  expect(draft().value).toBe("Unsent")
})

it("overrides mute once, isolates helper credentials, and preserves the draft on next turn and regeneration", async () => {
  connection()
  expect(speaker().options[2].text).toContain("已静音")
  speaker().value = "b"
  draft().value = "Draft"
  const key = q("input[type=password]")
  key.value = crypto.randomUUID()
  const helperKey = q(".tavern-helper input[type=password]")
  const address = q(".tavern-helper input[type=url]")
  const model = q("[aria-label=辅助模型名称]")
  model.value = "secondary"
  click("下一轮")
  expect(bridge.TavernGroupSend).not.toHaveBeenCalled()
  await Promise.resolve()
  address.value = "https://secondary.invalid"
  helperKey.value = crypto.randomUUID()
  address.dispatchEvent(new Event("input"))
  expect(helperKey.value).toBe("")
  bridge.TavernGroupSend.mockResolvedValue(room)
  click("下一轮")
  await vi.waitFor(() => expect(speaker().value).toBe(""))
  expect(bridge.TavernGroupSend).toHaveBeenCalledExactlyOnceWith(
    "a",
    "room",
    "",
    "b",
    expect.any(String),
    expect.objectContaining({ model: "primary" }),
    { endpoint: address.value, model: "secondary", key: "" },
  )
  expect(draft().value).toBe("Draft")
  helperKey.value = crypto.randomUUID()
  bridge.TavernGroupRegenerate.mockResolvedValue(room)
  click("重新生成")
  expect(q(".tavern-bubble strong").textContent).toBe("Bell")
  expect(bridge.TavernGroupRegenerate).toHaveBeenCalledExactlyOnceWith(
    "a",
    "room",
    1,
    expect.any(String),
    expect.objectContaining({ model: "primary" }),
    expect.objectContaining({ model: "secondary" }),
  )
  await vi.waitFor(() => expect(q(".tavern-pending")).toBeNull())
  expect(draft().value).toBe("Draft")
  dispose?.()
  dispose = undefined
  expect(helperKey.value + key.value).toBe("")
})

it("lets a group use an existing director plan or explicitly request a new one", async () => {
  connection()
  const casting = { ...group, activation: "director" }
  const next = { ...room, group: casting }
  bridge.TavernSetGroup.mockResolvedValue(next)
  bridge.TavernGroupSend.mockResolvedValue(next)
  draft().value = "Not sent"
  click("群聊设置")
  const activation = q<HTMLSelectElement>("dialog > label select")
  activation.value = "director"
  activation.dispatchEvent(new Event("change"))
  expect(q<HTMLParagraphElement>("dialog > label:has(select) + p").hidden).toBe(false)
  click("保存", "dialog")
  await vi.waitFor(() => expect(speaker().options[0].text).toContain("导演选角"))
  expect(bridge.TavernSetGroup).toHaveBeenCalledExactlyOnceWith("a", "room", casting)
  q("[aria-label=辅助模型名称]").value = "secondary"
  q("[aria-label=辅助模型地址]").value = "https://helper.invalid"
  click("下一轮")
  await vi.waitFor(() => expect(document.body.textContent).toContain("没有可用的选角建议"))
  expect(bridge.TavernRunDirector).not.toHaveBeenCalled()
  expect(bridge.TavernGroupSend.mock.calls[0][6].model).toBe("")
  const state = { enabled: false, running: false, every: 1, stale: false, updatedAt: 0 }
  bridge.TavernDirector.mockResolvedValue(state)
  bridge.TavernRunDirector.mockResolvedValue(state)
  click("导演")
  await vi.waitFor(() => expect(button("生成建议", "dialog").disabled).toBe(false))
  click("生成建议", "dialog")
  expect(bridge.TavernRunDirector).toHaveBeenCalledExactlyOnceWith("a", "room", {
    endpoint: "https://helper.invalid",
    model: "secondary",
    key: "",
  })
  expect(draft().value).toBe("Not sent")
})

it("streams a separate literal bubble per speaker and reopens the committed path after cancellation", async () => {
  connection()
  draft().value = "Hello"
  let fail!: (err: Error) => void
  let release!: () => void
  const cancel = vi.fn(() => {
    fail(new Error("cancelled"))
    return new Promise<void>(resolve => (release = resolve))
  })
  bridge.TavernGroupSend.mockReturnValue(Object.assign(new Promise((_, reject) => (fail = reject)), { cancel }))
  bridge.TavernChat.mockResolvedValue(complete)
  click("发送")
  click("发送")
  expect(bridge.TavernGroupSend).toHaveBeenCalledExactlyOnceWith(
    "a",
    "room",
    "Hello",
    "",
    expect.any(String),
    expect.anything(),
    { endpoint: "", model: "", key: "" },
  )
  const [event, emit] = listen.mock.calls[0]
  expect(event).toBe("tavern:" + bridge.TavernGroupSend.mock.calls[0][4])
  const first = { characterId: "a", name: "Anna", completed: 0, total: 2, userSaved: true }
  emit({ data: { ...first, delta: "<b>Answer</b>" } })
  emit({ data: { ...first, completed: 1 } })
  emit({ data: { ...first, characterId: "b", name: "Bell", completed: 1, delta: "partial" } })
  expect(q("[role=log]").textContent).toContain("本轮已完成 1/2")
  expect([...document.querySelectorAll(".tavern-pending")].map(b => b.textContent)).toEqual([
    "<b>Answer</b>",
    "partial",
  ])
  expect(q(".tavern-pending b")).toBeNull()
  click("停止生成")
  await Promise.resolve()
  expect(bridge.TavernChat).toHaveBeenCalledOnce()
  release()
  await vi.waitFor(() => expect(q("[role=log]").textContent).not.toContain("partial"))
  expect(cancel).toHaveBeenCalledOnce()
  expect(off).toHaveBeenCalledOnce()
  expect(bridge.TavernChat).toHaveBeenLastCalledWith("a", "room")
  expect(document.querySelectorAll(".tavern-bubble.mine")).toHaveLength(1)
  expect(q("[role=log]").textContent).toContain("Answer")
  expect(draft().value).toBe("")
  expect(document.body.textContent).toContain("已停止生成")
})

it("blocks duplicate sends when the host cannot be read and checks the saved user line before retry", async () => {
  connection()
  draft().value = "Hello"
  bridge.TavernGroupSend.mockRejectedValue(new Error("tavern/model-unreachable"))
  bridge.TavernChat.mockRejectedValueOnce(new Error("busy")).mockResolvedValueOnce(complete)
  click("发送")
  await vi.waitFor(() => expect(button("发送").disabled).toBe(true))
  click("发送")
  expect(bridge.TavernGroupSend).toHaveBeenCalledOnce()
  click("刷新")
  await vi.waitFor(() => expect(button("发送").disabled).toBe(false))
  expect(draft().value).toBe("")
  expect(q("[role=log]").textContent).toContain("Answer")
  draft().value = "New"
  bridge.TavernChat.mockResolvedValue(complete)
  click("发送")
  await vi.waitFor(() => expect(bridge.TavernChat).toHaveBeenCalledTimes(4))
  expect(draft().value).toBe("New")
})

it("manual mode saves text without a model and requires a speaker for an empty continuation", async () => {
  const manual = { ...group, activation: "manual", members: [] }
  bridge.TavernSetGroup.mockResolvedValue({ ...room, group: manual })
  click("群聊设置")
  click("保存", "dialog")
  await vi.waitFor(() => expect(speaker().options.length).toBe(1))
  click("下一轮")
  expect(bridge.TavernGroupSend).not.toHaveBeenCalled()
  expect(document.body.textContent).toContain("手动模式下，请点名")
  draft().value = "My line"
  bridge.TavernGroupSend.mockResolvedValue({
    ...room,
    group: manual,
    messages: [...room.messages, { role: "user", content: "My line" }],
  })
  click("发送")
  await vi.waitFor(() => expect(draft().value).toBe(""))
  expect(bridge.TavernGroupSend).toHaveBeenCalledExactlyOnceWith(
    "a",
    "room",
    "My line",
    "",
    expect.any(String),
    { endpoint: "", model: "", key: "" },
    { endpoint: "", model: "", key: "" },
  )
  expect(q(".tavern-bubble.mine").textContent).toContain("My line")
  expect(document.body.textContent).toContain("本轮没有角色接话")
})

it("a missing card remains editable, cannot be named, and a failed save keeps the original group", async () => {
  const missing = { ...guest, characterId: "missing" }
  const existing = { ...group, members: [host, missing] }
  bridge.TavernChat.mockResolvedValue({ ...room, id: "other", group: existing })
  const select = q<HTMLSelectElement>("[aria-label=选择酒馆对话]")
  select.value = "other"
  select.dispatchEvent(new Event("change"))
  await vi.waitFor(() => expect(speaker().options[2]?.text).toContain("不可用"))
  expect(speaker().options[2].disabled).toBe(true)
  bridge.TavernSetGroup.mockRejectedValueOnce(new Error("tavern/group-members"))
  click("群聊设置")
  q("dialog [aria-label='移除 missing · 不可用']").click()
  click("保存", "dialog")
  await vi.waitFor(() => expect(q("dialog .problem").textContent).toContain("请检查发言名单"))
  expect(bridge.TavernSetGroup).toHaveBeenCalledExactlyOnceWith("a", "other", { ...existing, members: [host] })
  q<HTMLDialogElement>("dialog").close()
  click("群聊设置")
  expect(q("dialog").textContent).toContain("missing · 不可用")
})

it("uses the main channel for an unnamed helper model and requires only the selected speaker’s endpoint", async () => {
  speaker().value = "b"
  click("下一轮")
  expect(bridge.TavernGroupSend).not.toHaveBeenCalled()
  await Promise.resolve()
  connection()
  bridge.TavernGroupSend.mockResolvedValue(room)
  click("下一轮")
  await vi.waitFor(() => expect(speaker().value).toBe(""))
  expect(bridge.TavernGroupSend.mock.calls[0][5].model).toBe("primary")
  expect(bridge.TavernGroupSend.mock.calls[0][6]).toEqual({ endpoint: "", model: "", key: "" })
  q("[aria-label=辅助模型名称]").value = "secondary"
  speaker().value = "a"
  click("下一轮")
  await vi.waitFor(() => expect(speaker().value).toBe(""))
  expect(bridge.TavernGroupSend.mock.calls[1][6].model).toBe("")
  q("input[placeholder=模型名称]").value = ""
  q(".tavern-helper input[type=url]").value = "https://secondary.invalid"
  speaker().value = "b"
  click("下一轮")
  await vi.waitFor(() => expect(bridge.TavernGroupSend).toHaveBeenCalledTimes(3))
  expect(bridge.TavernGroupSend.mock.calls[2][6].model).toBe("secondary")
})
