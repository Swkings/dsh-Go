// @vitest-environment jsdom
import { afterEach, beforeEach, beforeAll, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const service = vi.hoisted(() => ({
  Live2D: vi.fn(),
  TavernShelf: vi.fn(),
  TavernPersonas: vi.fn(),
  TavernChat: vi.fn(),
  TavernTree: vi.fn(),
  TavernSetHidden: vi.fn(),
  TavernChange: vi.fn(),
  TavernDeleteChat: vi.fn(),
  TavernDeleteCharacter: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("@wailsio/runtime", () => ({ Events: {}, System: { IsMobile: () => false } }))

const owner = {
  card: { id: "owner", name: "Aster" },
  chats: [
    { id: "room", updatedAt: 1 },
    { id: "second", updatedAt: 2 },
  ],
}
const other = { card: { id: "other", name: "June" }, chats: [] }
const room = {
  id: "room",
  title: "Harbor",
  user: "Me",
  messages: [{ role: "assistant", content: "Opening" }],
  branches: [{ node: 1, speaker: "Aster", choices: [] }],
}
const second = { ...room, id: "second", title: "Cave" }
const opening = {
  node: 1,
  parent: 0,
  role: "character",
  speaker: "Aster",
  speakerId: "owner",
  label: "Intro",
  preview: "Opening",
  current: true,
  hidden: false,
  siblingIndex: 0,
  siblingCount: 1,
  at: "2026-01-01",
}
const path = {
  ...opening,
  node: 2,
  parent: 1,
  role: "user",
  speaker: "Me",
  preview: "Hello",
  label: "",
  siblingCount: 2,
}
const fork = {
  ...path,
  node: 3,
  current: false,
  siblingIndex: 1,
  label: "Other",
  preview: "Alternate",
  hidden: true,
}
const system = {
  ...opening,
  node: 4,
  parent: 3,
  current: false,
  role: "system",
  speaker: "",
  label: "",
  hidden: true,
  preview: "<img src=x> token=fixture",
}
const tree = [opening, path, fork, system]
const q = <T extends HTMLElement = HTMLButtonElement>(css: string) => document.querySelector<T>(css)!
const tick = () => vi.advanceTimersByTimeAsync(0)
const click = async (css: string) => {
  q(css).click()
  await tick()
}
const item = (id: number) => '.tavern-tree-item[data-node="' + id + '"] '
const draft = () => q<HTMLTextAreaElement>("textarea[aria-label=酒馆消息]")
let dispose: ReturnType<typeof tavern.mount>

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  HTMLElement.prototype.scrollIntoView = vi.fn()
})
async function mount() {
  dispose = tavern.mount(q("#root"), {} as ToolContext)
  await tick()
  draft().value = "draft"
}
beforeEach(async () => {
  vi.resetAllMocks()
  vi.useFakeTimers()
  service.Live2D.mockResolvedValue({ installed: false })
  service.TavernPersonas.mockResolvedValue({ personas: [], defaultPersonaId: "" })
  service.TavernShelf.mockResolvedValue([owner, other])
  service.TavernChat.mockResolvedValue(room)
  service.TavernTree.mockResolvedValue(tree)
  document.body.innerHTML = "<section id='root'></section><div id='notice'></div>"
  await mount()
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
})

it("renders the full tree, restores a hidden side path and jumps to it without dropping the draft", async () => {
  await click(".tavern-tree-open")
  expect(service.TavernTree).toHaveBeenCalledExactlyOnceWith("owner", "room")
  expect([...document.querySelectorAll<HTMLElement>(".tavern-tree-item")].map(n => n.dataset.node)).toEqual([
    "1",
    "3",
    "4",
    "2",
  ])
  expect(q(item(3)).textContent).toContain("2/2")
  expect(q(item(3) + ".tavern-tree-go").disabled).toBe(true)
  expect(q(item(4) + ".tavern-tree-go").disabled).toBe(true)
  expect(q(item(4) + ".tavern-tree-restore")).toBeNull()
  expect(q("dialog img")).toBeNull()
  expect(q("dialog").textContent).not.toContain("fixture")
  service.TavernSetHidden.mockResolvedValue(room)
  service.TavernTree.mockResolvedValue([opening, path, { ...fork, hidden: false }, system])
  await click(item(3) + ".tavern-tree-restore")
  expect(service.TavernSetHidden).toHaveBeenCalledExactlyOnceWith("owner", "room", 3, false)
  expect(service.TavernTree).toHaveBeenCalledTimes(2)
  expect(service.TavernChange).not.toHaveBeenCalled()
  expect(q(item(3) + ".tavern-tree-go").disabled).toBe(false)
  service.TavernChange.mockResolvedValue({
    ...room,
    messages: [room.messages[0], { role: "user", content: "Alternate" }],
    branches: [room.branches[0], { node: 3, choices: [] }],
  })
  await click(item(3) + ".tavern-tree-go")
  expect(service.TavernChange).toHaveBeenCalledExactlyOnceWith("owner", "room", 3, "select", "")
  expect(q("dialog")).toBeNull()
  expect(q(".tavern-jump").dataset.node).toBe("3")
  expect(draft().value).toBe("draft")
})

it("hides the last visible message from the transcript and recovers it using the tree", async () => {
  const blank = { ...room, messages: [], branches: [] }
  service.TavernSetHidden.mockResolvedValueOnce(blank).mockResolvedValueOnce(room).mockResolvedValueOnce(blank)
  const hidden = [{ ...opening, hidden: true }]
  service.TavernTree.mockResolvedValueOnce(hidden).mockResolvedValueOnce([opening]).mockResolvedValueOnce(hidden)
  await click(".tavern-hide")
  expect(q(".tavern-bubble")).toBeNull()
  expect(q("#notice").textContent).toContain("分支树")
  await click(".tavern-tree-open")
  await click(".tavern-tree-restore")
  expect(q(".tavern-bubble").textContent).toContain("Opening")
  await click(".tavern-tree-hide")
  expect(q(".tavern-bubble")).toBeNull()
  expect(service.TavernSetHidden.mock.calls).toEqual(
    [true, false, true].map(hidden => ["owner", "room", 1, hidden]),
  )
  expect(draft().value).toBe("draft")
})

it("rejects a stale selection and ignores late reads after the dialog closes", async () => {
  service.TavernChange.mockResolvedValue(room)
  await click(".tavern-tree-open")
  await click(item(2) + ".tavern-tree-go")
  expect(q("dialog .problem").textContent).toContain("消息已变更")
  expect(q(".tavern-bubble").textContent).toContain("Opening")
  const old = q(item(1) + ".tavern-tree-hide")
  q<HTMLDialogElement>("dialog").close()
  old.click()
  expect(service.TavernSetHidden).not.toHaveBeenCalled()
  let done!: (value: typeof tree) => void
  service.TavernTree.mockImplementationOnce(() => new Promise(resolve => (done = resolve)))
  await click(".tavern-tree-open")
  const dialog = q<HTMLDialogElement>("dialog")
  dialog.close()
  done(tree)
  await tick()
  expect(dialog.querySelector("li")).toBeNull()
})

it("targets one chat, rejects stale confirmation, retains data on failure and reopens a remaining chat", async () => {
  await click(".tavern-delete-chat")
  const dialog = q("dialog")
  expect(dialog.textContent).toContain("Harbor")
  expect(dialog.textContent).toContain("Aster")
  expect(dialog.textContent).toContain("room")
  expect(dialog.textContent).toContain("全部分支和隐藏消息")
  expect(document.activeElement).toBe(q(".tavern-delete-cancel"))
  const old = q(".tavern-delete-confirm")
  await click(".tavern-delete-cancel")
  old.click()
  expect(service.TavernDeleteChat).not.toHaveBeenCalled()
  service.TavernDeleteChat.mockRejectedValueOnce(new Error("tavern/chat-busy"))
  await click(".tavern-delete-chat")
  await click(".tavern-delete-confirm")
  expect(q("dialog .problem").textContent).toContain("稍后重试")
  expect(draft().value).toBe("draft")
  expect(service.TavernShelf).toHaveBeenCalledOnce()
  service.TavernShelf.mockResolvedValue([{ ...owner, chats: [owner.chats[1]] }, other])
  service.TavernChat.mockResolvedValue(second)
  await click(".tavern-delete-confirm")
  expect(service.TavernDeleteChat).toHaveBeenLastCalledWith("owner", "room")
  expect(service.TavernChat).toHaveBeenLastCalledWith("owner", "second")
  expect(q("dialog")).toBeNull()
  expect(draft().value).toBe("")
  expect(service.TavernDeleteCharacter).not.toHaveBeenCalled()
})

it("explains cascading deletion, respects the host check and verifies the resulting shelf", async () => {
  await click(".tavern-delete-character")
  expect(q("dialog").textContent).toContain("名下的 2 段对话")
  expect(q("dialog").textContent).toContain("已有发言仍会保留")
  service.TavernDeleteCharacter.mockRejectedValueOnce(new Error("tavern/group-host-in-use"))
  await click(".tavern-delete-confirm")
  expect(q("dialog .problem").textContent).toContain("主持的群聊")
  expect(draft().value).toBe("draft")
  expect(q(".tavern-bubble").textContent).toContain("Opening")
  service.TavernShelf.mockResolvedValue([other])
  await click(".tavern-delete-confirm")
  expect(service.TavernDeleteCharacter).toHaveBeenLastCalledWith("owner")
  expect(q<HTMLSelectElement>("select[aria-label=选择角色]").value).toBe("other")
  expect(q(".tavern-bubble")).toBeNull()
  expect(q(".tavern-tree-open").hidden).toBe(true)
})

it("does not offer deletion while the card hosts a group chat", async () => {
  dispose?.()
  q("#root").replaceChildren()
  service.TavernShelf.mockResolvedValue([{ ...owner, chats: [{ ...owner.chats[0], groupTitle: "Team" }] }])
  await mount()
  await click(".tavern-delete-character")
  expect(q(".tavern-delete-confirm").hidden).toBe(true)
  await click(".tavern-delete-confirm")
  expect(service.TavernDeleteCharacter).not.toHaveBeenCalled()
})

it("locks repeated deletion and retries only verification when the read fails or is stale", async () => {
  let done!: () => void
  service.TavernDeleteCharacter.mockImplementation(() => new Promise<void>(resolve => (done = resolve)))
  await click(".tavern-delete-character")
  await click(".tavern-delete-confirm")
  await click(".tavern-delete-confirm")
  service.TavernShelf.mockRejectedValueOnce(new Error("read"))
    .mockResolvedValueOnce([owner])
    .mockResolvedValueOnce([])
  done()
  await tick()
  expect(q(".tavern-library").disabled).toBe(true)
  expect(q("#root > .problem").textContent).toContain("核对删除结果")
  await click("#root > .problem button")
  expect(q(".tavern-library").disabled).toBe(true)
  await click("#root > .problem button")
  expect(q(".tavern-library").disabled).toBe(false)
  expect(q(".tavern-notes").textContent).not.toContain("Aster")
  expect(service.TavernDeleteCharacter).toHaveBeenCalledExactlyOnceWith("owner")
})
