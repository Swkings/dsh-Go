// @vitest-environment jsdom
import { WorkspaceFeed } from "./workspaceFeed"
import { expect, it, vi } from "vitest"
import { Laptop } from "lucide"
import { connectPage } from "./connect"
import { Navigation } from "./navigation"
import { SessionArchive } from "./sessionArchive"
import { SessionList } from "./sessions"

// jsdom declares HTMLDialogElement but has no modal lifecycle.
HTMLDialogElement.prototype.showModal = function () {
  this.open = true
}
HTMLDialogElement.prototype.close = function () {
  this.open = false
  this.dispatchEvent(new Event("close"))
}

const api = vi.hoisted(() => ({
  sessions: vi.fn(),
  loadSessionSeen: async () => ({ scope: "", baseline: null, seen: {} }),
  promptConnection: async () => "owner",
  searchSessions: async () => ({ items: [] }),
  canDelete: vi.fn(),
  delete: vi.fn(),
}))
vi.mock("./api", () => ({
  api,
  subscribe: (_: string, __: unknown, next: (event: unknown) => void) => {
    queueMicrotask(() => next({ type: "ready" }))
    return vi.fn()
  },
}))

it("移动端提供配对和直连，提交后清空链接并遮蔽错误中的凭据", async () => {
  const launch = "http://localhost/?token=example"
  const connect = vi.fn().mockRejectedValue(new Error("连接失败 " + launch))
  const open = vi.fn()
  const page = connectPage(
    {
      workspaces: new WorkspaceFeed(vi.fn()),
      connected: false,
      connectedMobile: false,
      connect,
      connectLocal: vi.fn(),
      connectSSH: vi.fn(),
      connectPair: vi.fn(),
      connectSaved: vi.fn(),
      connectedCloud: false,
      connectCloud: vi.fn(),
      cloudDisconnected: vi.fn(),
      connectMobile: vi.fn(),
      disconnect: vi.fn(),
      open,
      openSession: vi.fn(),
      usePrompt: vi.fn(),
      notify: vi.fn(),
    },
    true,
  )
  document.body.replaceChildren(page)
  expect(page.querySelector(".connect-local, .manage")).toBeNull()
  page.querySelector<HTMLButtonElement>(".connect-primary")!.click()
  expect(open).toHaveBeenCalledWith("pair")
  page.querySelector<HTMLButtonElement>(".connect-cloud")!.click()
  expect(open).toHaveBeenCalledWith("cloudAccount")
  const input = page.querySelector("input")!
  expect(input.type).toBe("password")
  input.value = launch
  page.querySelector("form")!.requestSubmit()
  expect(connect).toHaveBeenCalledExactlyOnceWith(launch)
  expect(input.value).toBe("")
  await vi.waitFor(() => expect(page.querySelector(".problem")?.textContent).toContain("连接失败"))
  expect(page.textContent).not.toContain("example")
  expect(input.disabled).toBe(false)
})

it("导航支持折叠、断开时进入本机、多组工具、快捷搜索和窄屏抽屉", () => {
  const narrow = { matches: false, onchange: vi.fn() }
  vi.stubGlobal("matchMedia", (query: string) =>
    query.includes("width") ? narrow : { matches: false, addEventListener: vi.fn() },
  )
  const tools = ["本机", "设备", "Agent", "蜂巢"].map(label => ({
    id: label,
    label,
    icon: Laptop,
    group: label === "蜂巢" ? "协作" : "连接",
    mount: vi.fn(),
  }))
  const open = vi.fn(),
    search = vi.fn()
  const nav = new Navigation(tools, document.createElement("section"), open, vi.fn(), search)
  const main = document.createElement("main")
  main.append(nav.header)
  document.body.replaceChildren(nav.sidebar, nav.shade, main)
  nav.setHost("")
  nav.sidebar.querySelector<HTMLButtonElement>('[data-id="本机"]')!.click()
  expect(open).toHaveBeenCalledWith("本机")

  const press = (key: string) => document.dispatchEvent(new KeyboardEvent("keydown", { key, ctrlKey: true }))
  press("k")
  expect(search).not.toHaveBeenCalled()
  nav.setHost("本机 DSH")
  press("b")
  expect(nav.sidebar.hidden).toBe(true)
  press("k")
  expect(nav.sidebar.hidden).toBe(false)
  expect(search).toHaveBeenCalledTimes(1)

  narrow.matches = true
  narrow.onchange()
  expect(nav.sidebar.hidden).toBe(true)
  press("b")
  expect(main.hasAttribute("inert")).toBe(true)
  nav.select("chat")
  expect(main.hasAttribute("inert")).toBe(false)
  expect(nav.sidebar.hidden).toBe(true)

  press("p")
  const entries = document.querySelectorAll<HTMLButtonElement>(".tool-dialog .tool-grid button")
  expect(entries).toHaveLength(4)
  entries[3].click()
  expect(open).toHaveBeenLastCalledWith("蜂巢")
})

it("搜索支持路径，主机拒绝删除时不提前移除会话", async () => {
  const removed = vi.fn()
  const sessions = new SessionList(vi.fn(), removed, vi.fn())
  document.body.replaceChildren(sessions.root)
  api.sessions.mockResolvedValue([
    { sessionId: "1", title: "列表甲", cwd: "/path/abc", running: false, updatedAt: Date.now() },
    { sessionId: "2", title: "列表乙", cwd: "/path/def", updatedAt: 0 },
  ])
  api.canDelete.mockResolvedValue(true)
  api.delete.mockResolvedValue("writer-held")
  sessions.reset(true, new SessionArchive(() => true))
  await vi.waitFor(() => expect(document.querySelectorAll(".session-row")).toHaveLength(2))
  const search = sessions.root.querySelector("input")!
  search.value = "ABC"
  search.dispatchEvent(new Event("input"))
  expect(document.querySelectorAll(".session-row")).toHaveLength(1)
  sessions.root.querySelector<HTMLButtonElement>(".session-row .icon-button")!.click()
  await vi.waitFor(() => expect(document.querySelector(".session-delete:enabled")).toBeTruthy())
  const remove = document.querySelector<HTMLButtonElement>(".session-delete")!
  remove.click()
  expect(api.delete).not.toHaveBeenCalled()
  document.querySelector<HTMLButtonElement>(".session-delete-review .danger")!.click()
  await vi.waitFor(() =>
    expect(document.querySelector(".session-delete-review")?.textContent).toContain("writer-held"),
  )
  expect(removed).not.toHaveBeenCalled()
  expect(document.querySelector(".session-row")?.textContent).toContain("列表甲")
  document.querySelector<HTMLButtonElement>(".session-delete-review .primary")!.click()
  remove.click()
  const previous = document.querySelector<HTMLButtonElement>(".session-delete-review .danger")!
  sessions.reset(true)
  expect(document.querySelector("dialog[open]")).toBeNull()
  previous.click()
  expect(api.delete).toHaveBeenCalledExactlyOnceWith("owner", "1")
})

it("独立引擎版可以直接从连接页进入手机引擎", () => {
  const open = vi.fn()
  const page = connectPage({ open } as unknown as import("./shell").ToolContext, true, true)
  const manage = page.querySelector<HTMLButtonElement>(".manage")!
  expect(manage.textContent).toContain("手机引擎")
  manage.click()
  expect(open).toHaveBeenCalledWith("mobile-engine")
})
