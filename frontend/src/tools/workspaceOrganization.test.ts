// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { WorkspaceFeed } from "../workspaceFeed"
import { parentFolder } from "../workspaceOrganization"
import { WorkspacePicker } from "../workspacePicker"
import { workspaces } from "./workspace"

const host = vi.hoisted(() => ({
  rpc: vi.fn(),
  create: vi.fn(),
  sessions: vi.fn(),
  subscribe: vi.fn(),
  loadWorkspaceSelection: vi.fn(),
  saveWorkspaceSelection: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: () => false } }))
vi.mock("../api", () => ({ api: host, rpc: host.rpc, subscribe: host.subscribe }))

const workspace = (workspaceId: string, path: string) => ({
  workspaceId,
  path,
  title: "App",
  sessionIds: [workspaceId],
})
const items = [
  workspace("a", "/root/a"),
  workspace("b", "/sdcard/docs/b"),
  workspace("c", "/sdcard/docs/c"),
  workspace("d", "/root/d"),
  workspace("e", "/root/e"),
]
const saved = {
  scope: "host",
  workspaceId: "b",
  organization: {
    pinned: ["e", "d"],
    groups: { a: "Studio", b: "Web", c: "Studio", d: "Studio" },
    recent: ["/one", "/two", "/three", "/four"],
  },
}
const settle = () => new Promise<void>(resolve => setTimeout(resolve, 0))
const dialog = () => document.querySelector("dialog")!
const button = (label: string, root: ParentNode = document) =>
  [...root.querySelectorAll("button")].find(b => b.textContent === label)!
const type = (value: string) => {
  const input = dialog().querySelector("input")!
  input.value = value
  input.dispatchEvent(new Event("input"))
}
const section = (path: string) =>
  [...document.querySelectorAll(".tool-card")].find(card => card.querySelector("p")?.textContent === path)!

beforeEach(() => {
  vi.resetAllMocks()
  document.body.innerHTML = '<div id="notice"></div>'
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  host.sessions.mockResolvedValue([])
  host.subscribe.mockReturnValue(vi.fn())
  host.loadWorkspaceSelection.mockResolvedValue(saved)
  host.rpc.mockResolvedValue(null)
})

function mount(mobile = false) {
  const picker = new WorkspacePicker(vi.fn(), vi.fn())
  picker.localMobile = mobile
  picker.reset(true)
  const feed = new WorkspaceFeed(vi.fn(), spaces => picker.setWorkspaces(spaces))
  feed.reset(true)
  const next = host.subscribe.mock.lastCall![2] as (frame: object) => void
  next({ type: "baseline", value: { items, pinnedSessionIds: ["a"] } })
  const page = document.createElement("div")
  document.body.append(picker.container, page)
  const openSession = vi.fn()
  const dispose = workspaces.mount(page, {
    workspaces: feed,
    workspacePicker: picker,
    connectedMobile: mobile,
    openSession,
  } as unknown as ToolContext)
  return { picker, feed, next, openSession, dispose }
}

it("按主机顺序显示置顶项，先分组再筛选路径和组名，选中同名目录的准确 ID", async () => {
  const { picker, next } = mount(true)
  await settle()
  const order = () => [...picker.root.options].map(o => o.value)
  expect(order()).toEqual(["", "d", "e", "a", "c", "b"])
  expect([...picker.root.querySelectorAll("optgroup")].map(g => g.label)).toEqual(["已置顶", "Studio", "Web"])
  const search = picker.container.querySelector("button")!
  expect(search.hidden).toBe(false)
  search.click()
  const labels = () => [...dialog().querySelectorAll(".workspace-results button")].map(b => b.textContent)
  type("  STUdio ")
  expect(labels()).toEqual(["App · ~/d", "App · ~/a", "App · 手机存储/docs/c"])
  type("no-match")
  expect(dialog().textContent).toContain("没有匹配的工作区")
  expect(picker.root.value).toBe("b")
  expect(host.saveWorkspaceSelection).not.toHaveBeenCalled()
  dialog().querySelector<HTMLButtonElement>('[aria-label="清除搜索"]')!.click()
  expect(labels()).toHaveLength(6)
  for (const q of ["/SDCARD/doc", "手机存储/doc"]) {
    type(q)
    expect(labels()).toEqual(["App · 手机存储/docs/c", "App · 手机存储/docs/b"])
  }
  button("App · 手机存储/docs/c").click()
  await picker.flush()
  expect(picker.members).toEqual(new Set(["c"]))
  expect(host.saveWorkspaceSelection).toHaveBeenCalledExactlyOnceWith({ scope: "host", workspaceId: "c" })
  next({ type: "remove", workspaceId: "a" })
  expect(search.hidden).toBe(true)
  expect(picker.root.value).toBe("c")
  await picker.flush()
})

it("置顶保留原组，取消后归位，现有组可复用，新建组按 24 个字素限制", async () => {
  const { picker, feed } = mount()
  await settle()
  const controls = (path: string, label: string) => button(label, section(path)).click()
  controls("/sdcard/docs/b", "置顶")
  expect(picker.layout.pinned).toEqual(["b", "e", "d"])
  expect(picker.layout.groups.get("b")).toBe("Web")
  controls("/root/e", "分组")
  expect([...dialog().querySelectorAll("button")].map(b => b.textContent).filter(Boolean)).toEqual([
    "未分组",
    "Studio",
    "Web",
    "新建分组",
  ])
  button("Web", dialog()).click()
  controls("/sdcard/docs/b", "取消置顶")
  expect(picker.root.value).toBe("b")
  expect(picker.root.selectedOptions[0].parentElement?.getAttribute("label")).toBe("Web")
  controls("/root/e", "分组 · Web")
  button("未分组", dialog()).click()
  expect(picker.layout.groups.has("e")).toBe(false)
  controls("/root/e", "分组")
  const name = "🧑‍💻".repeat(24)
  type(name + "x")
  expect(button("新建分组").disabled).toBe(true)
  type(" " + name + " ")
  button("新建分组").click()
  await picker.flush()
  expect(host.saveWorkspaceSelection).toHaveBeenLastCalledWith({
    ...saved,
    organization: { ...saved.organization, groups: { ...saved.organization.groups, e: name } },
  })
  expect(feed.pinned).toEqual(["a"])
  expect(host.rpc.mock.calls.map(c => c[0])).toEqual(["deepseekChatImport/limits"])
})

it("只有主机确认删除后才清理本机选择、置顶与组名，保留最近目录", async () => {
  const { picker, feed, next } = mount()
  await settle()
  picker.select("d")
  await picker.flush()
  host.rpc.mockResolvedValueOnce({ deleted: false }).mockResolvedValueOnce({ deleted: true })
  button("移除", section("/root/d")).click()
  button("确定").click()
  await settle()
  expect(dialog().textContent).toContain("主机未确认工作区")
  expect(picker.root.value).toBe("d")
  expect(feed.spaces.has("d")).toBe(true)
  button("确定").click()
  await settle()
  await picker.flush()
  expect(picker.root.value).toBe("")
  expect(host.saveWorkspaceSelection).toHaveBeenLastCalledWith({
    scope: "host",
    workspaceId: "",
    organization: {
      pinned: ["e"],
      groups: { a: "Studio", b: "Web", c: "Studio" },
      recent: saved.organization.recent,
    },
  })
  next({ type: "remove", workspaceId: "d" })
  next({ type: "upsert", workspace: items[3] })
  expect(picker.layout.groups.has("d")).toBe(false)
  expect(picker.layout.pinned).toEqual(["e"])
  expect(host.saveWorkspaceSelection).toHaveBeenCalledTimes(2)
})

it("删除帧先于偏好返回仍清理，首次基线暂缺的条目不被误删，切换主机丢弃搜索状态", async () => {
  let restore!: (value: unknown) => void
  host.loadWorkspaceSelection.mockReturnValueOnce(new Promise(resolve => (restore = resolve)))
  const { picker, next, dispose } = mount()
  next({ type: "replace", value: { items: items.slice(1) } })
  restore({
    ...saved,
    workspaceId: "a",
    organization: { pinned: ["a", "absent"], groups: { a: "Studio", absent: "Hidden" } },
  })
  await settle()
  await picker.flush()
  expect(host.saveWorkspaceSelection).toHaveBeenCalledExactlyOnceWith({
    scope: "host",
    workspaceId: "",
    organization: { pinned: ["absent"], groups: { absent: "Hidden" }, recent: [] },
  })
  next({ type: "upsert", workspace: items[0] })
  picker.container.querySelector("button")!.click()
  type("Studio")
  dispose?.()
  host.loadWorkspaceSelection.mockResolvedValueOnce({ scope: "guest", workspaceId: "" })
  picker.reset(true)
  await settle()
  expect(dialog()).toBeNull()
  expect(picker.layout.groups.size).toBe(0)
})

it("最近目录按添加成功时的父目录去重，选择已登记目录保留较新的列表，点击前不读最近目录", async () => {
  const { picker, feed } = mount()
  await settle()
  expect(["/", "/one", "/a/b/", "C:\\work"].map(parentFolder)).toEqual([undefined, "/", "/a", undefined])
  const level = { path: "/home", crumbs: [], entries: [] }
  host.rpc
    .mockResolvedValueOnce(level)
    .mockResolvedValueOnce({ ...level, path: "/two" })
    .mockRejectedValueOnce(new Error("denied"))
    .mockResolvedValueOnce({ workspace: { ...items[0], sessionIds: [] }, created: false })
  button("添加文件夹").click()
  await settle()
  expect(host.rpc).toHaveBeenCalledTimes(2)
  expect(host.rpc).toHaveBeenLastCalledWith("directoryPicker/list", {})
  button("/two").click()
  await settle()
  expect(host.rpc).toHaveBeenLastCalledWith("directoryPicker/list", { path: "/two" })
  type("/two/app/")
  button("添加").click()
  await settle()
  expect(picker.root.value).toBe("b")
  expect(host.saveWorkspaceSelection).not.toHaveBeenCalled()
  button("添加").click()
  await settle()
  await picker.flush()
  expect(feed.spaces.get("a")?.sessionIds).toEqual(["a"])
  expect(picker.root.value).toBe("a")
  expect(host.saveWorkspaceSelection).toHaveBeenLastCalledWith({
    scope: "host",
    workspaceId: "a",
    organization: { ...saved.organization, recent: ["/two", "/one", "/three", "/four"] },
  })
  const added = workspace("new", "/new/app")
  host.rpc.mockResolvedValueOnce(level).mockResolvedValueOnce({ workspace: added, created: true })
  button("添加文件夹").click()
  await settle()
  type(added.path)
  button("添加").click()
  await settle()
  await picker.flush()
  expect(picker.root.value).toBe("new")
  expect(picker.layout.recent).toEqual(["/new", "/two", "/one", "/three"])
})

it("从工作区新建对话同步侧栏选择，页面离开后添加回执不得写入新主机", async () => {
  const { picker, openSession, dispose, feed } = mount()
  await settle()
  host.create.mockResolvedValueOnce("chat")
  button("新对话", section("/root/a")).click()
  await settle()
  await picker.flush()
  expect(host.create).toHaveBeenCalledExactlyOnceWith("", "a")
  expect(openSession).toHaveBeenCalledExactlyOnceWith("chat")
  expect(picker.root.value).toBe("a")
  let done!: (value: unknown) => void
  host.rpc
    .mockResolvedValueOnce({ path: "/home", crumbs: [], entries: [] })
    .mockReturnValueOnce(new Promise(resolve => (done = resolve)))
  button("添加文件夹").click()
  await settle()
  button("添加").click()
  dispose?.()
  host.loadWorkspaceSelection.mockResolvedValueOnce({ scope: "other", workspaceId: "" })
  picker.reset(true)
  feed.reset(true)
  done({ workspace: workspace("late", "/home") })
  await settle()
  expect(feed.spaces.size).toBe(0)
  expect(picker.layout.recent).toEqual([])
  expect(host.saveWorkspaceSelection).toHaveBeenCalledTimes(1)
})

it("偏好恢复前已收到删除帧时，切换主机的 flush 等待归属清理写入", async () => {
  let load!: (value: unknown) => void
  let savedToVault!: () => void
  host.loadWorkspaceSelection.mockReturnValueOnce(new Promise(resolve => (load = resolve)))
  host.saveWorkspaceSelection.mockReturnValueOnce(new Promise<void>(resolve => (savedToVault = resolve)))
  const { picker, next } = mount()
  next({ type: "remove", workspaceId: "b" })
  const done = vi.fn()
  const switching = picker.flush().then(done)
  load(saved)
  await settle()
  expect(host.saveWorkspaceSelection).toHaveBeenCalledOnce()
  expect(done).not.toHaveBeenCalled()
  savedToVault()
  await switching
  expect(done).toHaveBeenCalledOnce()
})

it("首次创建的默认工作区支持本地化标题筛选，远程主机不替换手机目录别名", async () => {
  const { picker, next } = mount()
  next({ type: "upsert", workspace: { ...items[1], title: "default-workspace" } })
  await settle()
  expect(picker.root.selectedOptions[0].text).toBe("默认工作区 · /sdcard/docs/b")
  picker.container.querySelector("button")!.click()
  type("默认工作区")
  expect(dialog().textContent).toContain("默认工作区 · /sdcard/docs/b")
  type("手机存储")
  expect(dialog().textContent).toContain("没有匹配的工作区")
})
