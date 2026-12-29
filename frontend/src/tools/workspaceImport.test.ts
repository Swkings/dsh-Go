// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { WorkspaceFeed } from "../workspaceFeed"
import { WorkspacePicker } from "../workspacePicker"
import { workspaces } from "./workspace"

const api = vi.hoisted(() => ({
  sessions: vi.fn(),
  loadWorkspaceSelection: vi.fn(),
  saveWorkspaceSelection: vi.fn(),
  previewLegacyWorkspaceOrganization: vi.fn(),
  applyLegacyWorkspaceOrganization: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: () => false } }))
vi.mock("../api", () => ({ api, rpc: async () => null }))

const preview = { previewId: "private-plan", pinned: 1, grouped: 1, skipped: 2 }
const imported = { pinned: ["b"], groups: { a: "Studio" } }
const settle = () => new Promise<void>(resolve => setTimeout(resolve, 0))
const button = (label: string) => [...document.querySelectorAll("button")].find(b => b.textContent === label)!
const choose = () => button("选择偏好文件")
const confirm = () => button("确认导入")
const restore = () => button("导入旧版置顶与分组")

async function mount(canImport = true) {
  const page = document.createElement("div")
  const picker = new WorkspacePicker(vi.fn(), vi.fn())
  const feed = new WorkspaceFeed(vi.fn(), spaces => picker.setWorkspaces(spaces))
  feed.loaded = true
  for (const id of ["a", "b"]) {
    feed.registered({ workspaceId: id, path: "/" + id, title: id, sessionIds: [id] })
  }
  api.loadWorkspaceSelection.mockResolvedValue({
    scope: "current",
    workspaceId: "a",
    organization: { recent: ["/keep"] },
    canImport,
  })
  picker.reset(true)
  picker.setWorkspaces(feed.spaces)
  document.body.append(picker.container, page)
  const dispose = workspaces.mount(page, { workspaces: feed, workspacePicker: picker } as ToolContext)
  expect(restore().hidden).toBe(true)
  await settle()
  return { picker, feed, dispose }
}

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
  api.sessions.mockResolvedValue([])
  api.previewLegacyWorkspaceOrganization.mockResolvedValue(preview)
  api.applyLegacyWorkspaceOrganization.mockResolvedValue(imported)
})

it("确认前只显示数量，确认后同步工作区页面和选择器，保留当前选择和最近目录", async () => {
  const { picker } = await mount()
  expect(restore().hidden).toBe(false)
  restore().click()
  expect(api.previewLegacyWorkspaceOrganization).not.toHaveBeenCalled()
  choose().click()
  await settle()
  expect(api.previewLegacyWorkspaceOrganization).toHaveBeenCalledExactlyOnceWith("current")
  const dialog = document.querySelector("dialog")!
  expect(dialog.textContent).toContain("置顶 1 项，分组 1 项，跳过 2 项。")
  expect(dialog.textContent).not.toContain(preview.previewId)
  expect(api.applyLegacyWorkspaceOrganization).not.toHaveBeenCalled()
  confirm().click()
  confirm().click()
  await picker.flush()
  await settle()
  expect(api.applyLegacyWorkspaceOrganization).toHaveBeenCalledExactlyOnceWith("current", preview.previewId)
  expect(restore().hidden).toBe(true)
  expect(picker.root.value).toBe("a")
  expect(picker.members).toEqual(new Set(["a"]))
  expect(picker.root.selectedOptions[0].parentElement?.getAttribute("label")).toBe("Studio")
  expect(picker.layout).toEqual({ pinned: ["b"], groups: new Map([["a", "Studio"]]), recent: ["/keep"] })
  expect(button("分组 · Studio")).toBeTruthy()
  expect(button("取消置顶")).toBeTruthy()
  expect(api.saveWorkspaceSelection).not.toHaveBeenCalled()
})

it("未识别的连接不提供导入", async () => {
  const { picker } = await mount(false)
  expect(restore().hidden).toBe(true)
  expect(picker.importScope).toBe("")
})

it("取消、无匹配和替换预览都不能确认旧结果，错误详情不进入页面", async () => {
  api.previewLegacyWorkspaceOrganization
    .mockResolvedValueOnce(preview)
    .mockResolvedValueOnce(null)
    .mockResolvedValueOnce({ previewId: "", pinned: 0, grouped: 0, skipped: 5 })
  await mount()
  restore().click()
  choose().click()
  await settle()
  const stale = confirm()
  choose().click()
  await settle()
  stale.click()
  expect(confirm()).toBeUndefined()
  choose().click()
  await settle()
  expect(confirm()).toBeUndefined()
  expect(document.body.textContent).toContain("跳过 5 项")
  expect(api.applyLegacyWorkspaceOrganization).not.toHaveBeenCalled()
  api.applyLegacyWorkspaceOrganization.mockRejectedValueOnce(new Error("workspace-import/unconfirmed private"))
  choose().click()
  await settle()
  confirm().click()
  await settle()
  expect(confirm()).toBeUndefined()
  expect(document.body.textContent).toContain("请重新连接后查看工作区")
  expect(document.body.textContent).not.toContain("private")
})

it("确认期间收到移除事件，等待回读和清理写入后才完成切换", async () => {
  const { picker, feed } = await mount()
  restore().click()
  choose().click()
  await settle()
  let finish!: (data: typeof imported) => void
  api.applyLegacyWorkspaceOrganization.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  let written!: () => void
  api.saveWorkspaceSelection.mockReturnValueOnce(new Promise<void>(resolve => (written = resolve)))
  confirm().click()
  await settle()
  feed.unregistered("b")
  const done = vi.fn()
  const switching = picker.flush().then(done)
  finish(imported)
  await settle()
  expect(done).not.toHaveBeenCalled()
  expect(api.saveWorkspaceSelection).toHaveBeenCalledExactlyOnceWith({
    scope: "current",
    workspaceId: "a",
    organization: { pinned: [], groups: imported.groups, recent: ["/keep"] },
  })
  written()
  await switching
  expect(done).toHaveBeenCalledOnce()
})

it("离开页面并切换主机后丢弃迟到的导入回执", async () => {
  const { picker, dispose } = await mount()
  restore().click()
  choose().click()
  await settle()
  let finish!: (data: typeof imported) => void
  api.applyLegacyWorkspaceOrganization.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  confirm().click()
  await settle()
  dispose?.()
  api.loadWorkspaceSelection.mockResolvedValueOnce({ scope: "other", workspaceId: "" })
  picker.reset(true)
  finish(imported)
  await settle()
  expect(document.querySelector("dialog")).toBeNull()
  expect(picker.layout.pinned).toEqual([])
  expect(picker.layout.groups.size).toBe(0)
  expect(api.saveWorkspaceSelection).not.toHaveBeenCalled()
  expect(document.querySelector("#notice")!.textContent).toBe("")
})
