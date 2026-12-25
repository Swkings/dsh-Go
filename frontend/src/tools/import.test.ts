// @vitest-environment jsdom
import { CancellablePromise } from "@wailsio/runtime/cancellable"
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { WorkspaceFeed } from "../workspaceFeed"
import { importDialog } from "./import"
import { workspaces } from "./workspace"

const host = vi.hoisted(() => ({
  ImportDeepSeek: vi.fn(),
  on: vi.fn(),
  off: vi.fn(),
  rpc: vi.fn(),
  sessions: vi.fn(),
  subscribe: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => host)
vi.mock("@wailsio/runtime", () => ({ Events: { On: host.on } }))
vi.mock("../api", () => ({ api: { sessions: host.sessions }, rpc: host.rpc, subscribe: host.subscribe }))

const limits = { account: true, maxUploadBytes: 25 * 1048576, maxSessions: 100 }
const archive = "选择 ZIP 并上传"
const account = "从主机已登录的账号导入"
const dialog = () => document.querySelector("dialog")!
const button = (label: string) =>
  [...document.querySelectorAll("button")].find(node => node.textContent === label)!
const settle = () => new Promise<void>(resolve => setTimeout(resolve, 0))
const workspace = { workspaceId: "target", title: "示例工作区", path: "/fixture", sessionIds: [] }

function job() {
  let resolve!: (result: unknown) => void
  let reject!: (error: Error) => void
  const cancel = vi.fn()
  const call = new CancellablePromise((ok, fail) => {
    resolve = ok
    reject = fail
  }, cancel)
  host.ImportDeepSeek.mockReturnValueOnce(call)
  return { resolve, reject, cancel }
}

function start(label: string) {
  const call = job()
  button(label).click()
  expect(host.ImportDeepSeek).toHaveBeenCalledExactlyOnceWith(
    expect.any(String),
    "target",
    "zh",
    label === account,
  )
  const [id] = host.ImportDeepSeek.mock.calls[0]
  expect(host.on).toHaveBeenCalledExactlyOnceWith("import:" + id, expect.any(Function))
  expect(dialog().textContent).toContain("等待主机响应")
  return call
}

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    if (!this.open) return
    this.open = false
    // A real dialog queues "close" after the current completion handler.
    queueMicrotask(() => this.dispatchEvent(new Event("close")))
  }
})

beforeEach(() => {
  vi.resetAllMocks()
  host.on.mockReturnValue(host.off)
  document.body.innerHTML = '<div id="notice"></div>'
})
afterEach(() => document.body.replaceChildren())

it.each([
  [archive, "too-large", "文件太大，超过了主机允许的上限"],
  [archive, "unreadable-archive", "无法读取所选文件"],
  [archive, "invalid-archive", "这不是 DeepSeek 导出的 ZIP"],
  [archive, "missing-manifest", "这不是 DeepSeek 导出的 ZIP"],
  [archive, "missing-index", "这不是 DeepSeek 导出的 ZIP"],
  [archive, "unsupported-version", "这不是 DeepSeek 导出的 ZIP"],
  [account, "signed-out", "主机上没有登录 DeepSeek 账号"],
  [account, "no-chat-account", "主机上没有登录 DeepSeek 账号"],
  [account, "no-chat-user", "主机上没有登录 DeepSeek 账号"],
  [account, "export-timeout", "DeepSeek 导出太久没完成"],
  [account, "account-request-failed", "没能从 DeepSeek 拿到导出"],
  [account, "download-failed", "没能从 DeepSeek 拿到导出"],
  [account, "interrupted", "连接断了，已导入的对话会保留"],
  [account, "private-diagnostic", "导入失败，请重试"],
])("describes %s failure %s without exposing a diagnostic", async (label, reason, expected) => {
  importDialog(workspace.workspaceId, workspace.title, limits)
  const call = start(label)
  call.reject(new Error("deepseekChatImport/" + reason))
  await settle()
  expect(dialog().textContent).toContain(expected)
  expect(dialog().textContent).not.toContain(reason)
  expect(host.off).toHaveBeenCalledOnce()
  button("关闭").click()
  await settle()
  expect(call.cancel).not.toHaveBeenCalled()
})

it("shows the target and host limits, hides unsupported account import and accepts a dismissed file picker", async () => {
  importDialog(workspace.workspaceId, workspace.title, { ...limits, account: false })
  expect(dialog().textContent).toContain("示例工作区")
  expect(dialog().textContent).toContain("100 个对话")
  expect(dialog().textContent).toContain("25 MiB")
  expect(button(account)).toBeUndefined()
  expect(host.ImportDeepSeek).not.toHaveBeenCalled()
  const call = start(archive)
  call.resolve(null)
  await settle()
  expect(dialog()).toBeNull()
  expect(host.off).toHaveBeenCalledOnce()
  expect(call.cancel).not.toHaveBeenCalled()
  expect(document.querySelector("#notice")!.textContent).toBe("")
})

it.each(["取消导入", "关闭窗口"])(
  "cancels the pending Wails response and detaches progress on %s",
  async action => {
    importDialog(workspace.workspaceId, workspace.title, limits)
    const call = start(account)
    if (action === "取消导入") button(action).click()
    else dialog().querySelector<HTMLButtonElement>("header button")!.click()
    await settle()
    expect(call.cancel).toHaveBeenCalledOnce()
    expect(host.off).toHaveBeenCalledOnce()
    if (action === "取消导入") {
      expect(dialog().textContent).toContain("已取消，已导入的对话会保留")
      button("关闭").click()
      await settle()
    }
    expect(dialog()).toBeNull()
    call.resolve({ sessionIds: ["late"], skipped: [], omittedByLimit: 0 })
    await settle()
    expect(host.off).toHaveBeenCalledOnce()
    expect(host.ImportDeepSeek).toHaveBeenCalledOnce()
    expect(document.body.textContent).toBe("")
  },
)

it("renders the import outcome and opens new sessions only after the workspace stream lists them", async () => {
  const root = document.createElement("div")
  document.body.append(root)
  const openSession = vi.fn()
  const stop = vi.fn()
  host.sessions.mockResolvedValue([])
  host.rpc.mockResolvedValue(limits)
  host.subscribe.mockReturnValue(stop)
  const feed = new WorkspaceFeed(vi.fn())
  feed.reset(true)
  const dispose = workspaces.mount(root, { workspaces: feed, openSession } as unknown as ToolContext)
  expect(host.rpc).toHaveBeenCalledWith("deepseekChatImport/limits")
  const [name, , update] = host.subscribe.mock.calls[0]
  expect(name).toBe("workspace/follow")
  update({ type: "baseline", value: { items: [workspace] } })
  await settle()
  button("导入历史").click()
  const call = start(account)
  const progress = host.on.mock.calls[0][1]
  progress({ data: { type: "export", state: "ready" } })
  expect(dialog().textContent).toContain("正在导出 · ready")
  progress({ data: { type: "download", received: 700 } })
  expect(dialog().textContent).toContain("已下载 700 字节")
  progress({ data: { type: "progress", done: 1, total: 2 } })
  expect(dialog().textContent).toContain("正在导入 1 / 2")
  call.resolve({
    workspaceId: workspace.workspaceId,
    workspacePath: workspace.path,
    sessionIds: ["imported"],
    conversationCount: 4,
    omittedByLimit: 2,
    skipped: [{ conversationId: "old", title: "历史记录", reason: "duplicate" }],
  })
  await settle()
  expect(dialog().textContent).toContain("已导入 1 个会话，跳过 1 个，超过上限 2 个。")
  expect(dialog().textContent).toContain("历史记录 · duplicate")
  expect(button("取消导入")).toBeUndefined()
  expect(host.off).toHaveBeenCalledOnce()
  expect(button("imported")).toBeUndefined()
  button("关闭").click()
  await settle()
  expect(call.cancel).not.toHaveBeenCalled()
  update({ type: "upsert", workspace: { ...workspace, sessionIds: ["imported"] } })
  button("imported").click()
  expect(openSession).toHaveBeenCalledExactlyOnceWith("imported")
  dispose?.()
  expect(stop).not.toHaveBeenCalled()
  feed.reset(false)
  expect(stop).toHaveBeenCalledOnce()
})

it.each(["success", "error"])("preserves a typed directory after a late default listing (%s)", async reply => {
  const root = document.createElement("div")
  document.body.append(root)
  const pending = CancellablePromise.withResolvers<unknown>()
  host.sessions.mockResolvedValue([])
  host.rpc.mockResolvedValueOnce(null).mockReturnValueOnce(pending.promise)
  host.subscribe.mockReturnValue(vi.fn())
  const feed = new WorkspaceFeed(vi.fn())
  feed.reset(true)
  const dispose = workspaces.mount(root, { workspaces: feed } as ToolContext)
  button("添加文件夹").click()
  const path = dialog().querySelector<HTMLInputElement>('input[type="text"]')!
  expect(host.rpc).toHaveBeenLastCalledWith("directoryPicker/list", {})
  path.value = "/project"
  path.dispatchEvent(new Event("input"))
  if (reply === "success") {
    pending.resolve({ path: "/default", crumbs: [], entries: [{ name: "old" }], canCreateDirectory: true })
  } else {
    pending.reject(new Error("stale directory"))
  }
  await settle()
  expect(path.value).toBe("/project")
  expect(dialog().textContent).not.toMatch(/stale directory|old/)
  expect(button("新建文件夹").hidden).toBe(true)
  button("添加").click()
  expect(host.rpc).toHaveBeenLastCalledWith("workspace/create", { request: { path: "/project" } })
  dispose?.()
  feed.reset(false)
})

it("offers session archive review from the ArkWeb workspace", async () => {
  vi.stubEnv("MODE", "ohos")
  try {
    const root = document.createElement("div")
    document.body.append(root)
    host.sessions.mockResolvedValue([])
    host.subscribe.mockReturnValue(vi.fn())
    const feed = new WorkspaceFeed(vi.fn())
    feed.reset(true)
    const dispose = workspaces.mount(root, { workspaces: feed } as ToolContext)
    const [, , update] = host.subscribe.mock.calls[0]
    update({ type: "baseline", value: { items: [{ ...workspace, sessionIds: ["local"] }] } })
    await settle()
    button("导出日志").click()
    expect(dialog().textContent).toContain("文件未加密")
    expect(button("选择保存位置")).toBeTruthy()
    expect(host.rpc).not.toHaveBeenCalled()
    dispose?.()
    feed.reset(false)
  } finally {
    vi.unstubAllEnvs()
  }
})
