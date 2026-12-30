// @vitest-environment jsdom
import { WorkspaceFeed } from "../workspaceFeed"
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { backups } from "./backup"

const backup = vi.hoisted(() => vi.fn())
const watch = vi.hoisted(() => vi.fn())
const subscribe = vi.hoisted(() =>
  vi.fn((_method, _params, next) => {
    next({
      type: "baseline",
      value: { items: [{ workspaceId: "space", title: "工作目录", sessionIds: ["one", "child", "empty"] }] },
    })
    return vi.fn()
  }),
)
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => vi.fn() } }))
vi.mock("../api", () => ({
  api: {
    backup,
    watchCloud: watch,
    sessions: async () => [
      { sessionId: "one", title: "根会话" },
      { sessionId: "child", parentSessionId: "one" },
      { sessionId: "empty", blank: true },
    ],
  },
  subscribe,
}))

HTMLDialogElement.prototype.showModal = function () {
  this.open = true
}
HTMLDialogElement.prototype.close = function () {
  this.open = false
  this.dispatchEvent(new Event("close"))
}

const saved = {
  backups: [{ id: "snap", title: "项目", source: "源主机", createdAt: 10, size: 42 }],
  restores: [],
  target: "target",
  host: "目标主机",
  canImport: true,
  canExport: true,
}

let dispose: void | (() => void)
let endConnection: () => void
beforeEach(() => {
  vi.useFakeTimers()
  backup.mockReset()
  subscribe.mockClear()
  watch.mockReset().mockImplementation(() => {
    const active = new Promise<void>(resolve => {
      endConnection = resolve
    })
    return Object.assign(active, { cancel: vi.fn(endConnection) })
  })
})

afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
})

async function mount(state: Record<string, unknown>) {
  backup.mockResolvedValueOnce(state)
  const root = document.createElement("section")
  document.body.append(root)
  dispose = backups.mount(root, {
    workspaces: new WorkspaceFeed(vi.fn()),
    connected: !!state.target,
    connectedCloud: !!state.target,
    connectedMobile: false,
    open: vi.fn(),
    openSession: vi.fn(),
    usePrompt: vi.fn(),
    notify: vi.fn(),
    connect: vi.fn(),
    connectLocal: vi.fn(),
    connectSSH: vi.fn(),
    connectMobile: vi.fn(),
    connectCloud: vi.fn(),
    cloudDisconnected: vi.fn(),
    connectPair: vi.fn(),
    connectSaved: vi.fn(),
    disconnect: vi.fn(),
  })
  await vi.advanceTimersByTimeAsync(0)
  return root
}

async function click(label: string) {
  const button = Array.from(document.querySelectorAll("button")).find(node => node.textContent === label)
  expect(button, label).toBeDefined()
  button!.click()
  await vi.advanceTimersByTimeAsync(0)
}

it("离线可查看与确认删除，不发起工作区请求", async () => {
  const root = await mount({ ...saved, target: "", canImport: false, canExport: false })
  expect(subscribe).not.toHaveBeenCalled()
  expect(watch).not.toHaveBeenCalled()
  expect(root.textContent).toContain("项目")
  expect(root.querySelector("select")).toBeNull()
  await click("删除")
  expect(backup).toHaveBeenCalledTimes(1)
  document.querySelector<HTMLDialogElement>("dialog")!.close()
  expect(backup).toHaveBeenCalledTimes(1)
})

it("断线后关闭恢复确认并清除主机、工作区与过期回调", async () => {
  const root = await mount(saved)
  await click("恢复")
  const before = document.querySelector<HTMLButtonElement>("dialog .danger")!
  endConnection()
  await vi.advanceTimersByTimeAsync(0)
  expect(document.querySelector("dialog")).toBeNull()
  expect(subscribe.mock.results[0].value).toHaveBeenCalled()
  subscribe.mock.calls[0][2]({ type: "upsert", workspace: { workspaceId: "old", title: "过期" } })
  expect(root.textContent).toContain("项目")
  expect(root.textContent).toContain("断开")
  expect(root.textContent).not.toContain("目标主机")
  expect(root.querySelector("select")).toBeNull()
  before.click()
  expect(backup).toHaveBeenCalledTimes(1)
})

it("切换账户时重新获取工作区并忽略上次连接结束信号", async () => {
  const root = await mount(saved)
  backup.mockResolvedValueOnce({ ...saved, target: "other", host: "另一台" })
  await click("刷新")
  expect(watch).toHaveBeenLastCalledWith("other")
  expect(subscribe).toHaveBeenCalledTimes(2)
  expect(root.textContent).toContain("另一台")
  expect(root.textContent).not.toContain("断开")
  expect(root.textContent).not.toContain("目标主机")
  await click("恢复")
  expect(document.querySelector("dialog")!.textContent).toContain("另一台")
})

it("断线时延迟返回的导出结果保留本机进度且不会重新启用旧主机", async () => {
  const root = await mount(saved)
  let finish!: (value: unknown) => void
  backup.mockReturnValueOnce(
    new Promise(resolve => {
      finish = resolve
    }),
  )
  await click("备份到本机")
  endConnection()
  await vi.advanceTimersByTimeAsync(0)
  finish({ ...saved, saved: 1 })
  await vi.advanceTimersByTimeAsync(0)
  expect(root.textContent).toContain("已保存 1 条")
  expect(root.textContent).not.toContain("目标主机")
  expect(root.querySelector("select")).toBeNull()
  expect(watch).toHaveBeenCalledTimes(1)
})

it("主机已创建对话但本机保存失败时断线仍保留核对 ID", async () => {
  const root = await mount(saved)
  await click("恢复")
  backup.mockResolvedValueOnce({
    ...saved,
    result: { sessionId: "created", attached: true },
    error: "backup/record",
  })
  await click("确定")
  endConnection()
  await vi.advanceTimersByTimeAsync(0)
  expect(root.textContent).toContain("已恢复对话 created")
  expect(root.textContent).toContain("本机未能保存")
  expect(root.textContent).toContain("断开")
})

it("确认期间工作区被移除时禁止导入", async () => {
  const root = await mount(saved)
  await click("恢复")
  subscribe.mock.calls[0][2]({ type: "remove", workspaceId: "space" })
  await click("确定")
  expect(root.textContent).toContain("目标工作区已移除")
  expect(backup).toHaveBeenCalledTimes(1)
})

it("备份范围默认整个工作区，单会话选择排除子会话和空会话", async () => {
  const root = await mount({ ...saved, canImport: false })
  const select = root.querySelector<HTMLSelectElement>('[aria-label="备份范围"]')!
  expect(select.options.length).toBe(2)
  expect(select.value).toBe("")
  select.value = "one"
  select.dispatchEvent(new Event("change"))
  backup.mockResolvedValueOnce({ ...saved, saved: 1, closeFailed: true })
  await click("备份到本机")
  expect(backup).toHaveBeenLastCalledWith({
    action: "export",
    sessionId: "one",
    workspaceId: "space",
    target: "target",
    titles: { one: "根会话" },
  })
  expect(root.textContent).toContain("已保存 1 条")
  expect(root.textContent).toContain("自动释放")
})

it("恢复前绑定已确认的主机和工作区，未知结果只能查询原请求", async () => {
  const state = { ...saved, canExport: false }
  const root = await mount(state)
  expect(document.querySelector('[aria-label="备份范围"]')).toBeNull()
  await click("恢复")
  expect(document.querySelector("dialog")!.textContent).toContain("目标主机 / 工作目录")
  expect(backup).toHaveBeenCalledTimes(1)
  const pending = { backupId: "snap", requestId: "original", host: "目标主机", sameHost: true, sameDevice: true }
  const unknown = { ...state, restores: [pending], result: pending, error: "backup/unknown" }
  backup.mockResolvedValueOnce(unknown)
  await click("确定")
  expect(backup).toHaveBeenLastCalledWith(
    expect.objectContaining({
      action: "restore",
      confirmed: true,
      target: "target",
      workspaceId: "space",
      id: "snap",
    }),
  )
  expect(root.textContent).toContain("结果未知")
  expect(Array.from(root.querySelectorAll("button")).some(b => b.textContent === "恢复")).toBe(false)
  backup.mockResolvedValueOnce(unknown)
  await click("查询原请求")
  expect(backup).toHaveBeenLastCalledWith({ action: "check", requestId: "original", target: "target" })
  expect(backup).toHaveBeenCalledTimes(3)
})

it("主机明确拒绝无效历史时显示原原因并且不重放", async () => {
  const root = await mount(saved)
  await click("恢复")
  backup.mockResolvedValueOnce({ ...saved, error: "IMPORT_INVALID_HISTORY" })
  await click("确定")
  expect(root.textContent).toContain("主机拒绝了这份备份")
  expect(root.textContent).not.toContain("结果未知")
  expect(backup).toHaveBeenCalledTimes(2)
})
