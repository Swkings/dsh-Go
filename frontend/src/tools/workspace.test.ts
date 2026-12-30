// @vitest-environment jsdom
import { afterEach, expect, test, vi } from "vitest"
import type { ToolContext } from "../shell"
import { companion } from "./companion"
import { splitInput } from "./terminal"
import { files, workspaces } from "./workspace"
import { SessionArchive } from "../sessionArchive"
import { WorkspaceFeed } from "../workspaceFeed"

const service = vi.hoisted(() => ({ Companion: vi.fn(), PreviewImage: vi.fn(), Tool: vi.fn() }))
const unarchive = vi.hoisted(() => vi.fn())
const setSessionsPinned = vi.hoisted(() => vi.fn())
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: () => false } }))
vi.mock("../api", () => ({
  subscribe: (_method: string, _args: unknown, next: (frame: unknown) => void) => {
    next({ kind: "ready" })
    return vi.fn()
  },
  rpc: async () => null,
  api: {
    sessions: async () => [{ sessionId: "here" }, { sessionId: "there" }],
    promptConnection: async () => "owner",
    unarchiveSession: unarchive,
    setSessionsPinned,
  },
}))

const root = document.createElement("div")
const ctx = { notify: vi.fn() } as unknown as ToolContext
afterEach(() => {
  root.replaceChildren()
  document.body.replaceChildren()
  vi.resetAllMocks()
})

test("terminal splits pasted text by host byte limit without splitting emoji", () => {
  const original = "a🐬b中文字𐀀"
  const parts = splitInput(original, 5)
  expect(parts.join("")).toBe(original)
  expect(parts.every(p => new TextEncoder().encode(p).length <= 5)).toBe(true)
  expect(parts[0]).toBe("a🐬")
})

test("工作区的归档标题需先恢复再打开，独立取消归档按钮只恢复", async () => {
  document.body.append(root)
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  const feed = new WorkspaceFeed(vi.fn())
  feed.loaded = true
  feed.archive = new SessionArchive(() => true)
  feed.archived = ["here", "missing"]
  const openSession = vi.fn()
  const stop = workspaces.mount(root, { ...ctx, workspaces: feed, openSession })
  await Promise.resolve()
  const section = [...root.querySelectorAll("details")].find(el => el.textContent?.includes("已归档"))!
  section.open = true
  section.dispatchEvent(new Event("toggle"))
  const byLabel = (label: string) => [...section.querySelectorAll("button")].find(b => b.textContent === label)
  expect(byLabel("missing")).toBeUndefined()
  byLabel("取消归档")!.click()
  await vi.waitFor(() => expect(unarchive).toHaveBeenCalledExactlyOnceWith("owner", "here"))
  byLabel("here")!.click()
  expect(openSession).not.toHaveBeenCalled()
  document.querySelector<HTMLButtonElement>("dialog .primary")!.click()
  await vi.waitFor(() => expect(openSession).toHaveBeenCalledExactlyOnceWith("here"))
  expect(unarchive).toHaveBeenCalledTimes(2)
  if (stop) stop()
})

test("leaving a file cancels pending image work and discards its late reply", async () => {
  service.Tool.mockResolvedValueOnce({ entries: [{ name: "first.png", type: "file" }] }).mockResolvedValueOnce({
    entries: [],
  })
  const cancel = vi.fn()
  let resolve!: (value: string) => void
  const image = new Promise<string>(done => {
    resolve = done
  })
  service.PreviewImage.mockReturnValue(Object.assign(image, { cancel }))
  const stop = files.mount(root, ctx)
  await vi.waitFor(() => expect(root.querySelector("select")).toBeTruthy())
  const select = root.querySelector("select")!
  select.value = "here"
  select.dispatchEvent(new Event("change"))
  await vi.waitFor(() => expect(root.textContent).toContain("first.png"))
  root.querySelector<HTMLButtonElement>(".file-row")!.click()
  expect(service.PreviewImage).toHaveBeenCalledWith("here", "first.png")
  select.value = "there"
  select.dispatchEvent(new Event("change"))
  resolve("data:image/png;base64,AA==")
  await vi.waitFor(() => expect(root.textContent).toContain("空目录"))
  expect(cancel).toHaveBeenCalledTimes(1)
  expect(root.querySelector("img")).toBeNull()
  if (stop) stop()
})

test("memory edits use the book revision and keep a conflicted draft", async () => {
  document.body.append(root)
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  const snapshot = {
    connection: "test-connection",
    asOf: Date.now(),
    storeId: "store",
    revision: 4,
    state: { activity: "idle", energy: 0.7, valence: 0.5, closeness: 0.4 },
    capabilities: { memories: true },
  }
  service.Companion.mockImplementation(async op => {
    if (op === "state") return snapshot
    if (op === "signals") return { available: false }
    if (op === "memories") return { storeId: "store", revision: 7, memories: [] }
    if (op === "remember") throw new Error("companion/conflict")
    throw new Error("unexpected operation " + op)
  })
  const stop = companion.mount(root, { ...ctx, connected: true })
  const button = (label: string) => [...document.querySelectorAll("button")].find(b => b.textContent === label)!
  await vi.waitFor(() => expect(button("添加记忆")).toBeTruthy())
  button("添加记忆").click()
  const draft = document.querySelector("textarea")!
  draft.value = "喜欢读书"
  button("保存").click()
  await vi.waitFor(() => expect(document.querySelector("dialog")?.textContent).toContain("重新读取并核对"))
  expect(service.Companion).toHaveBeenLastCalledWith(
    "remember",
    expect.objectContaining({
      connection: "test-connection",
      storeId: "store",
      expectedRevision: 7,
      memory: expect.objectContaining({ text: draft.value }),
    }),
  )
  expect(document.querySelector("textarea")?.value).toBe("喜欢读书")
  if (stop) stop()
})

test("工作区操作针对单个物理会话，失联时不重试也不报告成功", async () => {
  document.body.append(root)
  const feed = new WorkspaceFeed(vi.fn())
  feed.loaded = true
  feed.archive = new SessionArchive(() => true)
  feed.pinned = ["here"]
  feed.archive.pins.sync(feed.pinned)
  feed.spaces.set("one", {
    workspaceId: "one",
    path: "/sample",
    title: "Sample",
    sessionIds: ["here", "there"],
  })
  const stop = workspaces.mount(root, { ...ctx, workspaces: feed })
  await Promise.resolve()
  const byLabel = (label: string) => [...root.querySelectorAll("button")].find(b => b.textContent === label)!
  setSessionsPinned.mockResolvedValueOnce(1)
  byLabel("取消置顶").click()
  await vi.waitFor(() => expect(ctx.notify).toHaveBeenCalledWith("已取消置顶 1 个对话"))
  expect(setSessionsPinned).toHaveBeenCalledExactlyOnceWith("owner", ["here"], false)
  setSessionsPinned.mockRejectedValueOnce(new Error("private host error"))
  byLabel("置顶").click()
  await vi.waitFor(() =>
    expect(ctx.notify).toHaveBeenCalledWith("置顶设置已确认 0 项，1 项未确认。请核对列表。"),
  )
  expect(setSessionsPinned).toHaveBeenCalledTimes(2)
  expect(setSessionsPinned).toHaveBeenLastCalledWith("owner", ["there"], true)
  if (stop) stop()
})
