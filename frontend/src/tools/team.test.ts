// @vitest-environment jsdom
import { afterEach, beforeEach, expect, test, vi } from "vitest"
import type { ToolContext } from "../shell"
import { team } from "./team"

const service = vi.hoisted(() => ({
  TeamBoard: vi.fn(),
  TeamInbox: vi.fn(),
  SetTeamEnabled: vi.fn(),
}))
const api = vi.hoisted(() => ({
  sessions: vi.fn(),
  subscribe: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api, subscribe: api.subscribe }))

const root = document.createElement("section")
const ctx = { openSession: vi.fn() } as unknown as ToolContext
const board = {
  rootId: "main",
  enabled: true,
  seq: 1,
  members: [
    { id: "main", name: "lead" },
    { id: "child", name: "reviewer" },
  ],
  tasks: [{ id: "task", subject: "Review", blockedBy: ["task-1"], writeScopeWarnings: ["overlap"] }],
}
let dispose: void | (() => void)
beforeEach(() => {
  document.body.append(root)
  api.sessions.mockResolvedValue([
    { sessionId: "main", title: "Example" },
    { sessionId: "child", origin: "subagent", running: true },
    { sessionId: "other", title: "Another" },
  ])
  service.TeamBoard.mockResolvedValue(board)
  api.subscribe.mockReturnValue(vi.fn())
})
afterEach(() => {
  if (dispose) dispose()
  root.replaceChildren()
  document.body.replaceChildren()
  vi.resetAllMocks()
})

function click(label: string) {
  const button = [...document.querySelectorAll("button")].find(item => item.textContent === label)
  if (!button) throw new Error("button unavailable: " + label)
  button.click()
}

test("only roots can be toggled, and a successful write reads the host state again", async () => {
  const off = vi.fn()
  api.subscribe.mockReturnValueOnce(off)
  service.TeamBoard.mockResolvedValueOnce({ rootId: "main", enabled: false })
  dispose = team.mount(root, ctx)
  await vi.waitFor(() => expect(root.textContent).toContain("开启团队模式"))
  expect(root.querySelectorAll("option")).toHaveLength(2)
  click("开启团队模式")
  await vi.waitFor(() => expect(root.textContent).toContain("关闭团队模式"))
  expect(service.SetTeamEnabled).toHaveBeenCalledExactlyOnceWith("main", true)
  expect(service.TeamBoard).toHaveBeenCalledTimes(2)
  expect(off).toHaveBeenCalledTimes(1)
  expect(root.textContent).toContain("依赖 task-1")
  expect(root.textContent).toContain("overlap")
  expect(root.textContent).toContain("运行中")
  click("打开成员会话")
  expect(ctx.openSession).toHaveBeenCalledWith("child")
})

test("a stale control callback cannot resurrect a previous conversation", async () => {
  dispose = team.mount(root, ctx)
  await vi.waitFor(() => expect(root.textContent).toContain("Review"))
  const previous = api.subscribe.mock.calls[0][2]
  service.TeamBoard.mockResolvedValueOnce(null)
  const select = root.querySelector("select")!
  select.value = "other"
  select.dispatchEvent(new Event("change"))
  await vi.waitFor(() => expect(root.textContent).toContain("没有团队任务板"))
  previous(board)
  expect(root.textContent).not.toContain("Review")
  const current = api.subscribe.mock.calls[1][2]
  current({ ...board, rootId: "other", enabled: null })
  expect(root.textContent).toContain("Review")
  expect(root.textContent).not.toContain("关闭团队模式")
  current(null)
  expect(root.textContent).not.toContain("Review")
})

test("failed member reads are visible alongside the available team messages", async () => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.remove()
  }
  service.TeamInbox.mockResolvedValue({
    unreadable: ["main"],
    messages: [{ senderId: "main", recipientId: "child", text: "check changes", time: 100 }],
  })
  dispose = team.mount(root, ctx)
  await vi.waitFor(() => expect(root.textContent).toContain("团队消息"))
  click("团队消息")
  await vi.waitFor(() => expect(document.querySelector("dialog")?.textContent).toContain("check changes"))
  expect(document.querySelector("dialog")?.textContent).toContain("无法读取 lead")
})
