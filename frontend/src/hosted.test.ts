// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { reviewExport } from "./export"
import { replay } from "./tools/replay"
import type { ToolContext } from "./shell"
import { hostedHistory } from "./hosted"

const api = vi.hoisted(() => ({
  publishHosted: vi.fn(),
  hostedLinks: vi.fn(),
  copyHosted: vi.fn(),
  openHosted: vi.fn(),
  deleteHosted: vi.fn(),
  saveConversation: vi.fn(),
  saveReplay: vi.fn(),
}))
vi.mock("./api", () => ({ api }))
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: () => true } }))

const now = Date.now()
const item = {
  id: "K123456789",
  title: "Shared conversation",
  createdAt: now,
  expiresAt: now + 30000,
  ttl: "30d",
  saved: true,
}

beforeEach(() => {
  vi.resetAllMocks()
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  document.body.replaceChildren()
})
afterEach(() => vi.useRealTimers())

const get = <E extends HTMLElement = HTMLButtonElement>(selector: string) => document.querySelector<E>(selector)!
const click = (label: string) =>
  [...document.querySelectorAll("button")].find(b => b.textContent === label)!.click()
function review() {
  reviewExport(
    item.title,
    [
      {
        seq: 1,
        time: now,
        role: "user",
        text: "First",
        attachments: [{ kind: "file", name: "notes.txt", attachmentId: "private-id" }],
      },
      { seq: 2, time: now + 1000, role: "assistant", text: "Second", reasoning: "private thought" },
      { seq: 3, time: now + 1200, role: "tool", text: "private tool" },
    ],
    true,
  )
  const change = get<HTMLSelectElement>(".export-options select")
  change.value = "hosted"
  change.dispatchEvent(new Event("change"))
  const submit = get(".export-dialog button.primary")
  expect(submit.disabled).toBe(true)
  const edit = get<HTMLTextAreaElement>(".replay-review article textarea")
  expect(edit.value).toBe("First\nnotes.txt")
  edit.value = "Reviewed"
  edit.dispatchEvent(new Event("input", { bubbles: true }))
  get(".export-dialog .actions input").click()
  submit.click()
  expect(api.publishHosted).not.toHaveBeenCalled()
  expect(get(".hosted-dialog").textContent).toContain("已核对的 2 条")
  expect(get(".hosted-dialog").textContent).toContain("go.chimneys.ai")
  return get(".hosted-dialog button.primary")
}

it("requires a second confirmation, uploads only reviewed fields once, and copies by ID on request", async () => {
  const share = review()
  const ttl = get<HTMLSelectElement>(".hosted-dialog select")
  expect(ttl.value).toBe("30d")
  ttl.value = "7d"
  api.publishHosted.mockResolvedValue({ ...item, saved: false })
  share.click()
  share.click()
  expect(api.publishHosted).toHaveBeenCalledExactlyOnceWith(
    {
      title: item.title,
      start: new Date(now).toISOString(),
      tools: false,
      thinking: false,
      entries: [
        { type: "user", t: 0, text: "Reviewed" },
        { type: "reply", t: 1000, text: "Second" },
      ],
    },
    "7d",
    true,
  )
  await Promise.resolve()
  expect(document.querySelector(".export-dialog")).toBeNull()
  expect(document.body.textContent).toContain("未能安全保存")
  expect(document.body.textContent).not.toContain(item.id)
  expect(api.copyHosted).not.toHaveBeenCalled()
  click("复制链接")
  expect(api.copyHosted).toHaveBeenCalledExactlyOnceWith(item.id)
  expect(api.saveReplay).not.toHaveBeenCalled()
})

it("cancelling leaves edits in place and clears the review checkbox", () => {
  review()
  click("取消")
  expect(api.publishHosted).not.toHaveBeenCalled()
  expect(get(".export-dialog button.primary").disabled).toBe(true)
  expect(get<HTMLTextAreaElement>(".replay-review article textarea").value).toBe("Reviewed")
})

it("does not retry a lost upload receipt or expose error details", async () => {
  const share = review()
  api.publishHosted.mockRejectedValue(new Error("hosted/unknown private-internal-detail"))
  share.click()
  await Promise.resolve()
  expect(share.disabled).toBe(true)
  expect(document.body.textContent).toContain("请勿重复上传")
  expect(document.body.textContent).not.toContain("private-internal-detail")
  share.click()
  expect(api.publishHosted).toHaveBeenCalledTimes(1)
})

it("opens clipboard and local history only by user action, ignores late replies after leaving", async () => {
  const parent = document.createElement("main")
  document.body.append(parent)
  const stop = replay.mount(parent, {} as ToolContext)
  expect(api.hostedLinks).not.toHaveBeenCalled()
  expect(api.openHosted).not.toHaveBeenCalled()
  api.openHosted.mockRejectedValueOnce(new Error("hosted/broken"))
  click("从剪贴板打开分享链接")
  expect(api.openHosted).toHaveBeenCalledExactlyOnceWith("")
  await Promise.resolve()
  expect(parent.textContent).toContain("请复制完整的分享链接")
  api.hostedLinks.mockResolvedValue([item, { ...item, id: "expired", expiresAt: now - 10 }])
  click("我的分享链接")
  await Promise.resolve()
  expect(document.querySelectorAll(".hosted-link")).toHaveLength(2)
  expect(document.querySelectorAll(".hosted-link:last-child button")).toHaveLength(1)
  expect(api.openHosted).toHaveBeenCalledTimes(1)
  api.openHosted.mockResolvedValue({ title: "late", entries: [] })
  click("打开回放")
  expect(api.openHosted).toHaveBeenLastCalledWith(item.id)
  if (stop) stop()
  await Promise.resolve()
  expect(parent.textContent).not.toContain("late")
})

it("requires deletion confirmation, supports undo and retains a failed deletion", async () => {
  vi.useFakeTimers()
  api.hostedLinks.mockResolvedValue([item])
  await hostedHistory(vi.fn())
  get(".hosted-link .danger").click()
  await vi.advanceTimersByTimeAsync(4000)
  expect(api.deleteHosted).not.toHaveBeenCalled()
  const confirm = () => get(".hosted-dialog:last-child .danger").click()
  confirm()
  await vi.advanceTimersByTimeAsync(3999)
  click("撤销删除")
  await vi.advanceTimersByTimeAsync(100)
  expect(api.deleteHosted).not.toHaveBeenCalled()
  api.deleteHosted.mockRejectedValueOnce(new Error("hosted/forbidden"))
  get(".hosted-link .danger").click()
  confirm()
  await vi.advanceTimersByTimeAsync(4000)
  expect(api.deleteHosted).toHaveBeenCalledExactlyOnceWith(item.id)
  expect(document.body.textContent).toContain("拒绝了此次操作")
  expect(document.querySelector(".hosted-link")).not.toBeNull()
  click("关闭")
  get(".hosted-link .danger").click()
  confirm()
  await vi.advanceTimersByTimeAsync(4000)
  expect(document.body.textContent).toContain("本机暂无分享记录")
})

it.each([
  ["share/dialog", "文件选择器"],
  ["share/write", "保存对话失败"],
])("translates mobile export errors %s", async (code, message) => {
  reviewExport("Chat", [{ seq: 1, role: "user", text: "Hi" }], false)
  api.saveConversation.mockRejectedValue(new Error(code))
  get(".export-dialog .actions input").click()
  get(".export-dialog button.primary").click()
  await Promise.resolve()
  expect(get(".problem").textContent).toContain(message)
})
