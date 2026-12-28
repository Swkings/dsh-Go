// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import { WorkspacePicker } from "./workspacePicker"

const api = vi.hoisted(() => ({ loadWorkspaceSelection: vi.fn(), saveWorkspaceSelection: vi.fn() }))
vi.mock("./api", () => ({ api }))

const spaces = new Map([
  ["a", { workspaceId: "a", title: "A", path: "/a", sessionIds: ["one"] }],
  ["b", { workspaceId: "b", title: "B", path: "/b", sessionIds: ["two"] }],
])
const saved = { scope: "host", workspaceId: "a" }
let picker: WorkspacePicker
const choose = vi.fn()
const select = (id: string) => {
  picker.root.value = id
  picker.root.dispatchEvent(new Event("change"))
}

beforeEach(() => {
  vi.resetAllMocks()
  document.body.innerHTML = '<div id="notice"></div>'
  picker = new WorkspacePicker(choose, vi.fn())
})

it.each([true, false])("切换主机时不短暂展示全部会话，偏好先返回 %s", async first => {
  api.loadWorkspaceSelection.mockResolvedValueOnce(saved)
  picker.reset(true)
  if (first) await Promise.resolve()
  else picker.setWorkspaces(spaces)
  expect(picker.pending).toBe(true)
  expect(picker.members?.size).toBe(0)
  expect(choose).toHaveBeenLastCalledWith("", "正在同步工作区…", true)
  if (first) picker.setWorkspaces(spaces)
  else await Promise.resolve()
  expect(picker.pending).toBe(false)
  expect(picker.root.value).toBe("a")
  expect(picker.members).toEqual(new Set(["one"]))
  expect(choose).toHaveBeenLastCalledWith("a", "A · /a", false)
  expect(api.saveWorkspaceSelection).not.toHaveBeenCalled()
})

it.each(["b", ""])("用户早于偏好返回选择 %j 时，仅使用迟到的作用域", async id => {
  let ready!: (value: typeof saved) => void
  api.loadWorkspaceSelection.mockReturnValueOnce(new Promise(resolve => (ready = resolve)))
  picker.reset(true)
  picker.setWorkspaces(spaces)
  select("b")
  select(id)
  expect(picker.pending).toBe(false)
  const flushed = picker.flush()
  ready(saved)
  await flushed
  expect(picker.root.value).toBe(id)
  expect(api.saveWorkspaceSelection).toHaveBeenLastCalledWith({ scope: "host", workspaceId: id })
  expect(choose.mock.calls.some(([choice]) => choice === "a")).toBe(false)
})

it("保存按序，等待期间只持久化最后选择，删除选中的工作区会清空", async () => {
  let ready!: () => void
  api.loadWorkspaceSelection.mockResolvedValueOnce(saved)
  api.saveWorkspaceSelection.mockReturnValueOnce(new Promise<void>(resolve => (ready = resolve)))
  picker.reset(true)
  picker.setWorkspaces(spaces)
  await Promise.resolve()
  select("b")
  await vi.waitFor(() => expect(api.saveWorkspaceSelection).toHaveBeenCalledOnce())
  select("")
  select("a")
  ready()
  await picker.flush()
  expect(api.saveWorkspaceSelection.mock.calls.map(([state]) => state.workspaceId)).toEqual(["b", "a"])
  picker.setWorkspaces(new Map())
  await picker.flush()
  expect(api.saveWorkspaceSelection).toHaveBeenLastCalledWith({ scope: "host", workspaceId: "" })
  expect(picker.root.hidden).toBe(true)
})

it("换主机丢弃旧加载结果，临时配对不写密钥库", async () => {
  let ready!: (value: typeof saved) => void
  api.loadWorkspaceSelection.mockReturnValueOnce(new Promise(resolve => (ready = resolve)))
  picker.reset(true)
  api.loadWorkspaceSelection.mockResolvedValueOnce({ scope: "", workspaceId: "" })
  picker.reset(true)
  picker.setWorkspaces(spaces)
  await Promise.resolve()
  select("b")
  ready(saved)
  await picker.flush()
  expect(picker.root.value).toBe("b")
  expect(api.saveWorkspaceSelection).not.toHaveBeenCalled()
})

it("主机暂缺保存的工作区时不清除偏好，写入失败只提示本次连接生效", async () => {
  api.loadWorkspaceSelection.mockResolvedValueOnce({ ...saved, workspaceId: "other" })
  api.saveWorkspaceSelection.mockRejectedValueOnce(new Error("private failure"))
  picker.reset(true)
  picker.setWorkspaces(spaces)
  await Promise.resolve()
  expect(picker.root.value).toBe("")
  expect(api.saveWorkspaceSelection).not.toHaveBeenCalled()
  select("b")
  await picker.flush()
  expect(document.body.textContent).toBe("未能保存工作区选择，本次连接仍可使用。")
  expect(picker.root.value).toBe("b")
})
