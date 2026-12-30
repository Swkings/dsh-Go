// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"

const api = vi.hoisted(() => ({
  connect: vi.fn(async () => "Computer"),
  savedComputers: async () => [{ id: "desk", name: "Saved computer" }],
  connectSaved: vi.fn(async (): Promise<{ dsh: boolean; name: string; pairTarget?: string }> => ({
    dsh: true, name: "Saved computer",
  })),
  watchPair: vi.fn<(target: string) => Promise<void>>(),
  reconnectPair: vi.fn(),
  reconnectCloud: vi.fn(),
  disconnect: vi.fn(async () => {}),
  hasMobileEngine: async () => false,
  pendingReplay: vi.fn(),
  resolveReplay: vi.fn(async () => null),
  onChat: vi.fn(),
  onReplyVersions: vi.fn(),
  promptConnection: vi.fn(async () => "1"),
  replyVersions: async () => ({ forks: [], recent: [] }),
  sessions: vi.fn(),
  loadDrafts: vi.fn(),
  saveDrafts: vi.fn(),
  saveLastSession: vi.fn(),
  loadSessionSeen: async () => ({ scope: "host", baseline: 5, seen: {} }),
  saveSessionSeen: vi.fn(),
  loadSessionFolders: async () => ({ scope: "host", folders: [] }),
  loadWorkspaceSelection: vi.fn(),
  watch: vi.fn(),
  unwatch: vi.fn(),
  send: vi.fn(),
  createNewChat: vi.fn(),
}))
const events = vi.hoisted(() => new Map<string, (data: unknown) => unknown>())
const ios = vi.hoisted(() => vi.fn(() => false))
const alerts = vi.hoisted(() => ({
  TakeChatAlertClick: vi.fn(async () => ""),
  ResolveChatAlert: vi.fn(async () => "another"),
  SyncChatAlerts: vi.fn(async () => {}),
  CloseChatBanner: vi.fn(async () => {}),
}))
const feeds = vi.hoisted(() => new Map<string, (frame: unknown) => void>())
vi.mock("./tools/index", async () => ({ tools: [(await import("./tools/pair")).pair] }))
vi.mock("./api", async original => ({
  ...(await original<typeof import("./api")>()),
  api,
  subscribe(name: string, _: unknown, on: (frame: unknown) => void) {
    feeds.set(name, on)
    return () => feeds.delete(name)
  },
}))
vi.mock("@wailsio/runtime", async () => ({
  ...(await import("./ohos")),
  System: { IsMobile: () => true, IsAndroid: () => !ios(), IsIOS: ios },
  Events: {
    On(name: string, listener: (data: unknown) => unknown) {
      events.set(name, listener)
      return () => events.delete(name)
    },
  },
}))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", async original => ({
  ...(await original<object>()),
  ...alerts,
  WatchAutoResume: async () => {},
  UnwatchAutoResume: async () => {},
}))

const saved = { scope: "host", lastSessionId: "saved", texts: [{ id: "saved", text: "draft" }] }
const rows = [
  { sessionId: "saved", title: "Previous", updatedAt: 2 },
  { sessionId: "another", title: "Chosen", updatedAt: 3 },
]
const tick = () => new Promise<void>(resolve => setTimeout(resolve, 0))
const title = () => document.querySelector(".page-title h1")!.textContent
const input = () => document.querySelector<HTMLTextAreaElement>(".composer textarea")!
const baseline = (archivedSessionIds: string[] = []) =>
  feeds.get("workspace/follow")!({
    type: "baseline",
    value: { items: [{ workspaceId: "work", title: "Work", sessionIds: ["another"] }], archivedSessionIds },
  })
const list = () => feeds.get("sessions")!({ type: "ready", scope: "host" })

async function connect() {
  const link = document.querySelector<HTMLInputElement>(".connect-link input")!
  link.value = "fixture"
  link.form!.requestSubmit()
  await vi.waitFor(() => expect(feeds.has("sessions")).toBe(true))
  list()
  await tick()
}

beforeEach(async () => {
  vi.resetModules()
  vi.clearAllMocks()
  api.promptConnection.mockResolvedValue("1")
  ios.mockReturnValue(false)
  feeds.clear()
  events.clear()
  api.pendingReplay.mockResolvedValue("")
  api.loadDrafts.mockResolvedValue(saved)
  api.sessions.mockResolvedValue(rows)
  api.loadWorkspaceSelection.mockResolvedValue({ scope: "host", workspaceId: "" })
  vi.stubGlobal("matchMedia", () => Object.assign(new EventTarget(), { matches: true }))
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  localStorage.setItem("dsh-go.language", "zh")
  document.body.innerHTML = '<div id="app"></div><div id="notice"></div>'
})

afterEach(() => {
  expect(api.send).not.toHaveBeenCalled()
  expect(api.createNewChat).not.toHaveBeenCalled()
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
  localStorage.clear()
  document.body.replaceChildren()
})

it.each(["Android", "iOS", "HarmonyOS"])("%s 通知冷启动等待手动连接并优先于恢复上次会话", async platform => {
  if (platform === "HarmonyOS") vi.stubEnv("MODE", "ohos")
  ios.mockReturnValue(platform === "iOS")
  alerts.TakeChatAlertClick.mockResolvedValueOnce("tap")
  await import("./main")
  expect(alerts.ResolveChatAlert).not.toHaveBeenCalled()
  expect(api.connect).not.toHaveBeenCalled()
  await connect()
  baseline()
  await tick()
  expect(alerts.ResolveChatAlert).toHaveBeenCalledExactlyOnceWith("1", "tap")
  expect(api.watch.mock.calls.map(([id]) => id)).toEqual(["another"])
  expect(alerts.SyncChatAlerts).toHaveBeenLastCalledWith("1", true, "another", expect.objectContaining({ enabled: true }))
})

it("同一主机逐项展示提醒，撤销一项不影响其余项或自动跳转", async () => {
  await import("./main")
  await connect()
  baseline()
  await tick()
  const send = (kind: string, key: string, connection = "1") =>
    events.get("chat:alert")!({ data: { connection, kind, key } })
  send("approval", "wrong", "other")
  send("question", "q")
  send("approval", "a")
  const panel = document.querySelector<HTMLElement>(".chat-alert")!
  expect(panel.textContent).toContain("向你提问")
  send("gone", "q")
  expect(panel.textContent).toContain("等你确认")
  expect(alerts.ResolveChatAlert).not.toHaveBeenCalled()
  panel.querySelector("button")!.click()
  await tick()
  expect(alerts.CloseChatBanner).toHaveBeenCalledExactlyOnceWith("1", "a")
  expect(alerts.ResolveChatAlert).toHaveBeenCalledExactlyOnceWith("1", "a")
  expect(panel.hidden).toBe(true)
  expect(title()).toBe("Chosen")
})

it("通知指向绑定手机记忆的会话时说明原因，保留当前草稿", async () => {
  await import("./main")
  await connect()
  baseline()
  await tick()
  alerts.TakeChatAlertClick.mockResolvedValueOnce("room")
  alerts.ResolveChatAlert.mockRejectedValueOnce(new Error("companion/phone-bound"))
  await events.get("chat:alert-click")!({})
  await tick()
  expect(document.getElementById("notice")!.textContent).toContain("请在原设备上继续")
  expect(title()).toBe("Previous")
  expect(input().value).toBe("draft")
})

it("系统点击等候当前确认框，已失效通知保留原会话草稿", async () => {
  await import("./main")
  await connect()
  baseline()
  await tick()
  const dialog = document.createElement("dialog")
  document.body.append(dialog)
  dialog.showModal()
  alerts.TakeChatAlertClick.mockResolvedValueOnce("gone")
  alerts.ResolveChatAlert.mockResolvedValueOnce("")
  await events.get("chat:alert-click")!({})
  expect(alerts.ResolveChatAlert).not.toHaveBeenCalled()
  dialog.close()
  await tick()
  expect(alerts.ResolveChatAlert).toHaveBeenCalledExactlyOnceWith("1", "gone")
  expect(title()).toBe("Previous")
  expect(input().value).toBe("draft")
  expect(document.querySelector("#notice")?.textContent).toContain("找不到此对话")
})

it("手动连接后等完整列表和归档快照，只恢复一次并加载对应草稿", async () => {
  await import("./main")
  expect(api.connect).not.toHaveBeenCalled()
  expect(api.loadDrafts).not.toHaveBeenCalled()
  await connect()
  expect(api.watch).not.toHaveBeenCalled()
  baseline()
  await tick()
  expect(title()).toBe("Previous")
  expect(input().value).toBe("draft")
  list()
  baseline()
  await tick()
  expect(api.watch.mock.calls.map(([id]) => id)).toEqual(["saved"])
  expect(api.saveLastSession).not.toHaveBeenCalled()
})

it.each(["archived", "removed", "subagent", "blank", "workspace"])("跳过不可见的会话 %s", async reason => {
  if (reason === "removed") api.sessions.mockResolvedValue(rows.slice(1))
  if (reason === "blank") api.sessions.mockResolvedValue([{ ...rows[0], blank: true }])
  if (reason === "subagent") api.sessions.mockResolvedValue([{ ...rows[0], origin: "subagent" }])
  if (reason === "workspace") api.loadWorkspaceSelection.mockResolvedValue({ scope: "host", workspaceId: "work" })
  await import("./main")
  await connect()
  baseline(reason === "archived" ? ["saved"] : [])
  await tick()
  api.sessions.mockResolvedValue(rows)
  list()
  baseline()
  await tick()
  expect(api.watch).not.toHaveBeenCalled()
  expect(title()).toBe("新对话")
})

it("安全存储延迟返回时选择新对话，当前已是空白仍清除记忆", async () => {
  let finish!: (result: typeof saved) => void
  api.loadDrafts.mockReturnValueOnce(new Promise(done => (finish = done)))
  await import("./main")
  await connect()
  baseline()
  document.querySelector<HTMLButtonElement>('header [aria-label^="新建对话"]')!.click()
  finish(saved)
  await tick()
  expect(api.saveLastSession).toHaveBeenCalledExactlyOnceWith("host", "")
  expect(api.watch).not.toHaveBeenCalled()
})

it("先输入草稿不被同步完成的旧会话打断", async () => {
  await import("./main")
  await connect()
  input().value = "writing"
  input().dispatchEvent(new Event("input"))
  baseline()
  await tick()
  expect(input().value).toBe("writing")
  expect(api.watch).not.toHaveBeenCalled()
})

it("先到的小组件点击在归属核对时也优先于恢复", async () => {
  await import("./main")
  await connect()
  let finish!: (connection: string) => void
  api.promptConnection.mockReturnValueOnce(new Promise(done => (finish = done)))
  const tap = events.get("pet:open")!({ data: { connection: "1", sessionID: "another" } })
  baseline()
  await tick()
  expect(api.watch).not.toHaveBeenCalled()
  finish("1")
  await tap
  await tick()
  expect(title()).toBe("Chosen")
  expect(api.saveLastSession).toHaveBeenCalledExactlyOnceWith("host", "another")
  expect(api.watch.mock.calls.map(([id]) => id)).toEqual(["another"])
})

it("冷启动分享查询未返回时不打开旧会话，分享取消也不抢回焦点", async () => {
  let finish!: (id: string) => void
  api.pendingReplay.mockReturnValueOnce(new Promise(done => (finish = done)))
  await import("./main")
  await connect()
  baseline()
  await tick()
  expect(api.watch).not.toHaveBeenCalled()
  finish("text:incoming")
  await tick()
  const dialog = document.querySelector<HTMLDialogElement>("dialog[open]")!
  expect(dialog.textContent).toContain("分享的文字")
  dialog.close()
  list()
  await tick()
  expect(api.watch).not.toHaveBeenCalled()
})

it("切换主机只清除选择，不把第二次连接当成冷启动", async () => {
  await import("./main")
  await connect()
  document.querySelector<HTMLButtonElement>(".host-picker")!.click()
  document.querySelector<HTMLButtonElement>("dialog button.danger")!.click()
  await vi.waitFor(() => expect(document.querySelector(".connect-link input")).toBeTruthy())
  api.loadDrafts.mockResolvedValue({ ...saved, scope: "next" })
  await connect()
  baseline()
  await tick()
  expect(api.saveLastSession).toHaveBeenCalledExactlyOnceWith("next", "")
  expect(api.watch).not.toHaveBeenCalled()
})

it("已打开的会话优先，迟到的工作区快照不切回旧会话", async () => {
  await import("./main")
  await connect()
  await events.get("pet:open")!({ data: { connection: "1", sessionID: "another" } })
  expect(title()).toBe("Chosen")
  baseline()
  await tick()
  expect(api.watch.mock.calls.map(([id]) => id)).toEqual(["another"])
})

async function connectSaved() {
  await import("./main")
  document.querySelector<HTMLButtonElement>(".connect-primary")!.click()
  await tick()
  expect(api.connectSaved).not.toHaveBeenCalled()
  const buttons = document.querySelectorAll<HTMLButtonElement>(".tool-page button")
  Array.from(buttons).find(button => button.textContent === "连接")!.click()
  await vi.waitFor(() => expect(feeds.has("sessions")).toBe(true))
  expect(api.connectSaved).toHaveBeenCalledExactlyOnceWith("desk", false)
  baseline()
  expect(api.watch).not.toHaveBeenCalled()
  list()
  await tick()
  expect(title()).toBe("Previous")
}

it("从已配对电脑页面手动连接，等主机列表返回再恢复", async () => {
  await connectSaved()
  expect(api.watchPair).not.toHaveBeenCalled()
})

it("配对断开只显示重连，手动确认后恢复同一会话，不重发或覆盖输入", async () => {
  const pair = { dsh: true, name: "Saved computer", pairTarget: "first" }
  let drop!: () => void
  api.connectSaved.mockResolvedValueOnce(pair)
  api.watchPair.mockImplementationOnce(() => new Promise<void>(resolve => (drop = resolve)))
  api.watchPair.mockImplementationOnce(() => new Promise<void>(() => {}))
  api.reconnectPair.mockRejectedValueOnce(new Error("gateway/unreachable"))
    .mockImplementationOnce(async () => {
      api.promptConnection.mockResolvedValue("2")
      return { ...pair, pairTarget: "second" }
    })
  await connectSaved()
  expect(api.watchPair).toHaveBeenCalledExactlyOnceWith("first")
  const button = [...document.querySelectorAll<HTMLButtonElement>(".app-header button")]
    .find(node => node.textContent === "重连")!
  expect(button.hidden).toBe(true)
  input().value = "unfinished"
  input().dispatchEvent(new Event("input"))
  drop()
  await tick()
  expect(button.hidden).toBe(false)
  expect(api.reconnectPair).not.toHaveBeenCalled()
  const retry = button.onclick!
  button.click()
  await vi.waitFor(() => expect(document.getElementById("notice")!.textContent).toContain("无法连接电脑"))
  expect(api.reconnectPair).toHaveBeenCalledExactlyOnceWith("first")
  expect(button.hidden).toBe(false)
  expect(input().value).toBe("unfinished")
  button.click()
  await vi.waitFor(() => expect(api.watchPair).toHaveBeenLastCalledWith("second"))
  retry.call(button, new PointerEvent("click"))
  await tick()
  expect(api.reconnectPair.mock.calls).toEqual([["first"], ["first"]])
  expect(api.reconnectCloud).not.toHaveBeenCalled()
  expect(api.connectSaved).toHaveBeenCalledOnce()
  expect(button.hidden).toBe(true)
  expect(api.watch.mock.calls.map(([id, , owner]) => [id, owner])).toEqual([["saved", "1"], ["saved", "2"]])
  expect(input().value).toBe("unfinished")
})
