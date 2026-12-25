// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import { Inbox } from "./inbox"

const { read, write } = vi.hoisted(() => ({ read: vi.fn(), write: vi.fn() }))
vi.mock("./api", () => ({ api: { inbox: read, updateInbox: write } }))

const row = { id: "same", revision: "rev", text: "hello", slot: "next-turn", human: true, attachments: 0 }
function state(items: unknown[], scope = "a") {
  return { items, scope, supported: true, readFailed: false }
}
const undo = () => document.querySelector<HTMLButtonElement>('[aria-label="撤回消息"]')!
const confirm = () => document.querySelector<HTMLButtonElement>("dialog > button")!

beforeEach(() => {
  read.mockReset()
  write.mockReset()
  document.body.replaceChildren()
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})

function create(restore = vi.fn(() => true)) {
  const inbox = new Inbox(restore)
  document.body.append(inbox.root)
  inbox.open("chat", true)
  return inbox
}

it("shows both slots, omits controls on jobs and only edits intact text", async () => {
  read.mockResolvedValue(
    state([
      { ...row, slot: "next-step", text: "first" },
      { ...row, attachments: 1 },
      { ...row, text: "token=hidden-value" },
      { ...row, human: false, background: true },
    ]),
  )
  const inbox = create()
  await vi.waitFor(() => expect(inbox.root.textContent).toContain("下一步"))
  expect(inbox.root.textContent).toContain("下一轮")
  expect(inbox.root.textContent).not.toContain("hidden-value")
  expect(inbox.root.querySelectorAll('[aria-label="撤回消息"]')).toHaveLength(3)
  expect(inbox.root.querySelectorAll('[aria-label="插入当前轮"]')).toHaveLength(2)
  expect(inbox.root.querySelectorAll('[aria-label="编辑待投递消息"]')).toHaveLength(1)
  inbox.refresh(false)
  await vi.waitFor(() => expect(inbox.root.querySelector('[aria-label="插入当前轮"]')).toBeNull())
})

it("sends a single scoped edit and applies the host readback", async () => {
  read.mockResolvedValue(state([row]))
  write.mockResolvedValue(state([{ ...row, text: "edited", revision: "new" }]))
  const inbox = create()
  await vi.waitFor(() => expect(undo()).toBeTruthy())
  inbox.root.querySelector<HTMLButtonElement>('[aria-label="编辑待投递消息"]')!.click()
  const editor = document.querySelector<HTMLTextAreaElement>("dialog textarea")!
  expect(editor.value).toBe(row.text)
  expect(confirm().disabled).toBe(true)
  editor.value = "edited"
  editor.dispatchEvent(new Event("input"))
  confirm().click()
  await vi.waitFor(() => expect(inbox.root.textContent).toContain("edited"))
  expect(write).toHaveBeenCalledExactlyOnceWith("chat", "a", row.id, row.revision, "edit", "edited")
})

it("coalesces splices during steering and does not retry uncertain writes", async () => {
  read.mockResolvedValueOnce(state([row])).mockResolvedValue(state([]))
  const inbox = create()
  await vi.waitFor(() => expect(undo()).toBeTruthy())
  write.mockRejectedValue(new Error("session/inbox-unconfirmed"))
  inbox.root.querySelector<HTMLButtonElement>('[aria-label="插入当前轮"]')!.click()
  inbox.refresh()
  inbox.refresh()
  await vi.waitFor(() => expect(inbox.root.textContent).toContain("不要重复发送"))
  expect(write).toHaveBeenCalledExactlyOnceWith("chat", "a", row.id, row.revision, "steer", "")
  expect(read).toHaveBeenCalledTimes(2)
  expect(inbox.root.textContent).not.toContain(row.text)
})

it("restores only after a confirmed withdrawal even if readback fails", async () => {
  read.mockResolvedValue(state([row]))
  const restore = vi.fn(() => false)
  const inbox = create(restore)
  await vi.waitFor(() => expect(undo()).toBeTruthy())
  undo().click()
  expect(restore).not.toHaveBeenCalled()
  write.mockResolvedValue({ ...state([]), readFailed: true })
  confirm().click()
  await vi.waitFor(() => expect(restore).toHaveBeenCalledExactlyOnceWith("hello"))
  expect(inbox.root.textContent).toContain("已确认操作")
  expect(inbox.root.textContent).toContain("放回草稿")
  expect(write).toHaveBeenCalledTimes(1)
})

it("drops delayed reads, detached buttons, dialogs and withdrawal replies on host changes", async () => {
  const restore = vi.fn(() => true)
  let finish!: (value: unknown) => void
  read
    .mockReturnValueOnce(
      new Promise(resolve => {
        finish = resolve
      }),
    )
    .mockResolvedValue(state([row], "b"))
  const inbox = create(restore)
  inbox.open("chat", true)
  finish(state([{ ...row, text: "old" }]))
  await vi.waitFor(() => expect(undo()).toBeTruthy())
  expect(inbox.root.textContent).not.toContain("old")
  const old = undo()
  old.click()
  inbox.open("chat", true)
  expect(document.querySelector("dialog")).toBeNull()
  await vi.waitFor(() => expect(undo()).toBeTruthy())
  old.click()
  expect(document.querySelector("dialog")).toBeNull()
  write.mockReturnValueOnce(
    new Promise(resolve => {
      finish = resolve
    }),
  )
  undo().click()
  confirm().click()
  inbox.open("other", true)
  finish(state([], "b"))
  await vi.waitFor(() => expect(undo()).toBeTruthy())
  expect(restore).not.toHaveBeenCalled()
  expect(write).toHaveBeenCalledExactlyOnceWith("chat", "b", row.id, row.revision, "remove", "")
})
