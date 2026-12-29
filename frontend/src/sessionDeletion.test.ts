// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage, languages, tr } from "./i18n"
import { ReplyIndex } from "./replyIndex"
import { SessionArchive } from "./sessionArchive"
import { SessionList } from "./sessions"

const api = vi.hoisted(() => ({
  promptConnection: vi.fn(),
  archiveSessions: vi.fn(),
  unarchiveSession: vi.fn(),
  sessions: vi.fn(),
  loadSessionFolders: vi.fn(),
  saveSessionFolders: vi.fn(),
  canDelete: vi.fn(),
  delete: vi.fn(),
}))
const subscribe = vi.hoisted(() => vi.fn())
vi.mock("./api", () => ({ api, subscribe }))

let list: SessionList
const removed = vi.fn()
const push = (data: object) => subscribe.mock.lastCall![2](data)
const tick = () => vi.advanceTimersByTimeAsync(0)
const q = <T extends HTMLElement = HTMLButtonElement>(selector: string) => document.querySelector<T>(selector)!
const menu = (id: string) => q('.session-row button[aria-label="' + tr("管理对话 · {0}", id) + '"]')
const remove = () => q(".session-delete")
const review = () => q<HTMLDialogElement>(".session-delete-review")
const confirm = () => q(".session-delete-review .danger")
const select = async () => {
  q(".session-folder-manage").click()
  q(".folder-bulk").click()
  q(".folder-select-all").click()
  await tick()
}
const row = (sessionId: string, updatedAt: number) => ({ sessionId, title: sessionId, updatedAt, running: false })
const rows = [
  row("branch", 6),
  row("root", 5),
  row("second", 4),
  row("last", 3),
  row("archived", 2),
  { ...row("child", 1), origin: "subagent", parentSessionId: "branch" },
  { ...row("blank", 0), blank: true },
]
const reset = () => {
  const host = new SessionArchive(() => true)
  host.pins.sync([], ["archived"])
  list.reset(true, host)
  list.organize([], ["archived"])
  list.setReplyIndex(
    new ReplyIndex({
      forks: [{ parentSessionId: "root", childSessionId: "branch", parentPromptSeq: 1, childPromptSeq: 1 }],
      recent: ["branch"],
    }),
  )
  push({ type: "ready", scope: "first" })
}

beforeEach(async () => {
  vi.useFakeTimers()
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  api.promptConnection.mockResolvedValue("host")
  api.canDelete.mockResolvedValue(true)
  api.loadSessionFolders.mockResolvedValue({ scope: "host", folders: [] })
  api.sessions.mockResolvedValue(rows)
  api.delete.mockResolvedValue("deleted")
  subscribe.mockImplementation(() => vi.fn())
  list = new SessionList(id => list.select(id), removed, vi.fn())
  document.body.innerHTML = '<div id="notice"></div>'
  document.body.append(list.root)
  reset()
  await tick()
})

afterEach(async () => {
  list.reset(false)
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
  await applyLanguage("zh")
})

it("只删除明确确认的物理会话，保留分叉和失败项，迟到的列表不能还原已确认删除", async () => {
  let finish!: (code: string) => void
  api.delete.mockReturnValueOnce(new Promise(resolve => (finish = resolve))).mockResolvedValueOnce("writer-held")
  await select()
  expect(api.canDelete).toHaveBeenCalledExactlyOnceWith("host")
  remove().click()
  expect(review().textContent).toContain("子代理")
  expect([...review().querySelectorAll("code")].map(c => c.textContent)).toEqual(["branch", "second", "last"])
  q(".session-delete-review .actions button").click()
  expect(api.delete).not.toHaveBeenCalled()
  remove().click()
  const submit = confirm()
  submit.click()
  submit.click()
  await tick()
  expect(api.delete).toHaveBeenCalledExactlyOnceWith("host", "branch")
  expect(removed).not.toHaveBeenCalled()
  expect(menu("root")).toBeNull()
  finish("deleted")
  await tick()
  expect(api.delete.mock.calls).toEqual([
    ["host", "branch"],
    ["host", "second"],
    ["host", "last"],
  ])
  expect(removed.mock.calls).toEqual([["branch"], ["last"]])
  expect(review().textContent).toContain("已删除 2 个，未确认 1 个")
  expect(review().textContent).toContain("writer-held")
  expect(menu("root")).toBeTruthy()
  expect(menu("branch")).toBeNull()
  expect(menu("last")).toBeNull()
  expect(
    [...document.querySelectorAll(".folder-checks input:checked + span")].map(node => node.textContent),
  ).toEqual(["second"])
  expect(api.archiveSessions).not.toHaveBeenCalled()
  expect(q(".session-archive-undo")).toBeNull()
})

it.each(["protocol-error", "connection-lost"])("回执异常 %s 停止本批且不重发后续项", async code => {
  if (code === "connection-lost") api.delete.mockRejectedValueOnce(new Error("private diagnostic"))
  else api.delete.mockResolvedValueOnce(code)
  await select()
  remove().click()
  confirm().click()
  await tick()
  expect(api.delete).toHaveBeenCalledOnce()
  expect(removed).not.toHaveBeenCalled()
  expect(review().textContent).toContain(code)
  expect(review().textContent).not.toContain("private")
  expect(review().textContent?.match(/not-attempted/g)).toHaveLength(2)
  expect(document.querySelectorAll(".folder-checks input:checked")).toHaveLength(3)
})

it("确认前重检运行状态、连接能力和已选择的版本，不继承失效的选择", async () => {
  await select()
  remove().click()
  push({ type: "status", sessionId: "second", running: true })
  expect(confirm().disabled).toBe(true)
  expect(review().textContent).toContain("停止正在运行的任务")
  push({ type: "status", sessionId: "second", running: false })
  expect(confirm().disabled).toBe(false)
  api.canDelete.mockResolvedValueOnce(false)
  push({ type: "ready", scope: "second" })
  expect(confirm().disabled).toBe(true)
  await tick()
  expect(review().textContent).toContain("不支持永久删除")
  push({ type: "ready", scope: "third" })
  await tick()
  expect(confirm().disabled).toBe(false)
  list.organize([], ["second", "archived"])
  expect(confirm().disabled).toBe(true)
  confirm().click()
  expect(api.delete).not.toHaveBeenCalled()
})

it("开始后按项复核，跳过新运行项并继续明确选择的其他项", async () => {
  let resolve!: (result: string) => void
  api.delete.mockReturnValueOnce(new Promise(done => (resolve = done)))
  await select()
  remove().click()
  confirm().click()
  push({ type: "status", sessionId: "second", running: true })
  resolve("deleted")
  await tick()
  expect(api.delete.mock.calls).toEqual([
    ["host", "branch"],
    ["host", "last"],
  ])
  expect(review().textContent).toContain("session-active")
})

it("切换后重连同一主机，过期弹窗和晚到回执都无效", async () => {
  await select()
  remove().click()
  const old = confirm()
  list.suspendSearch()
  list.resumeSearch()
  old.click()
  expect(api.delete).not.toHaveBeenCalled()
  let finish!: (code: string) => void
  api.delete.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  await select()
  remove().click()
  confirm().click()
  reset()
  finish("deleted")
  await tick()
  expect(api.delete).toHaveBeenCalledOnce()
  expect(removed).not.toHaveBeenCalled()
  expect(menu("branch")).toBeTruthy()
  expect(q("#notice").textContent).toBe("")
})

it("未完成的归档不进入删除选择，删除同组其他版本不挤掉撤销", async () => {
  menu("branch").click()
  q(".session-archive").click()
  await select()
  remove().click()
  const reviewed = [...review().querySelectorAll("code")].map(c => c.textContent)
  expect(reviewed).toEqual(["root", "second", "last"])
  confirm().click()
  await tick()
  q(".session-archive-undo button").click()
  expect(menu("branch")).toBeTruthy()
  expect(api.archiveSessions).not.toHaveBeenCalled()
  expect(api.delete).not.toHaveBeenCalledWith("host", "branch")
})

it("归档对话可永久删除，无需先恢复", async () => {
  q(".session-archived-filter").click()
  q(".session-row button").click()
  await tick()
  remove().click()
  confirm().click()
  await tick()
  expect(api.delete).toHaveBeenCalledExactlyOnceWith("host", "archived")
  expect(api.unarchiveSession).not.toHaveBeenCalled()
  expect(q("#notice").textContent).toBe("已永久删除 1 个对话")
})

it("六种语言区分检查失败和主机不支持，检查失败不显示底层错误", async () => {
  for (const code of Object.keys(languages)) {
    await applyLanguage(code)
    list.relabel()
    api.canDelete.mockRejectedValueOnce(new Error("private diagnostic"))
    menu("second").click()
    await tick()
    expect(remove().disabled).toBe(true)
    expect(remove().textContent).toBe(tr("永久删除"))
    expect(document.body.textContent).toContain(tr("暂时无法检查删除条件，请刷新或重新连接。"))
    expect(document.body.textContent).not.toContain("private")
    q<HTMLDialogElement>("dialog").close()
  }
})
