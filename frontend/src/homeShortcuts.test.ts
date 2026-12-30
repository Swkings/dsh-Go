// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"

const api = vi.hoisted(() => ({
  connect: vi.fn(async () => "Computer"),
  savedComputers: async () => [],
  disconnect: vi.fn(async () => {}),
  hasMobileEngine: async () => false,
  pendingReplay: async () => "",
  onChat: vi.fn(),
  onReplyVersions: vi.fn(),
  promptConnection: vi.fn(async () => "1"),
  replyVersions: async () => ({ forks: [], recent: [] }),
  sessions: vi.fn(),
  loadDrafts: vi.fn(),
  saveLastSession: vi.fn(),
  loadSessionSeen: async () => ({ scope: "host", baseline: 5, seen: {} }),
  saveSessionSeen: vi.fn(),
  loadSessionFolders: async () => ({ scope: "host", folders: [] }),
  loadWorkspaceSelection: async () => ({ scope: "host", workspaceId: "" }),
  watch: vi.fn(),
  unwatch: vi.fn(),
  send: vi.fn(),
  createNewChat: vi.fn(),
}))
const feeds = vi.hoisted(() => new Map<string, (frame: unknown) => void>())
const android = vi.hoisted(() => vi.fn(() => false))
const events = vi.hoisted(() => new Map<string, (event: unknown) => unknown>())
const native = vi.hoisted(() => ({
  SpeechCatalog: vi.fn(),
  SpeechTranscribe: vi.fn(),
  UpdateHomeShortcuts: vi.fn(),
  ResolveHomeShortcut: vi.fn(),
  SpeechSystemGeneration: async () => "1",
  SpeechDictation: vi.fn(async () => "device"),
}))
vi.mock("./tools/index", () => ({ tools: [] }))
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
  System: { IsMobile: () => true, IsAndroid: android, IsIOS: () => !android() },
  Events: {
    On(name: string, listen: (event: unknown) => unknown) {
      events.set(name, listen)
      return () => events.delete(name)
    },
  },
}))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", async original => ({
  ...(await original<object>()),
  ...native,
  TakeChatAlertClick: async () => "",
  SyncChatAlerts: async () => {},
  WatchAutoResume: async () => {},
  UnwatchAutoResume: async () => {},
}))

const tap = (action: string) => {
  window.dshHomeShortcut = action
  window.dispatchEvent(new Event("dsh:home-shortcut"))
}
const tick = () => new Promise<void>(resolve => setTimeout(resolve, 0))
const title = () => document.querySelector(".page-title h1")!.textContent
const input = () => document.querySelector<HTMLTextAreaElement>(".composer textarea")!
const link = () => document.querySelector<HTMLInputElement>(".connect-link input")!
const list = () => feeds.get("sessions")!({ type: "ready", scope: "host" })
const baseline = () =>
  feeds.get("workspace/follow")!({ type: "baseline", value: { items: [], archivedSessionIds: ["archived"] } })

async function connect() {
  link().value = "fixture"
  link().form!.requestSubmit()
  await vi.waitFor(() => expect(feeds.has("sessions")).toBe(true))
  list()
  await tick()
}

beforeEach(() => {
  vi.resetModules()
  vi.clearAllMocks()
  android.mockReturnValue(false)
  feeds.clear()
  events.clear()
  api.loadDrafts.mockResolvedValue({
    scope: "host",
    lastSessionId: "saved",
    texts: [
      { id: "", text: "new draft" },
      { id: "saved", text: "saved draft" },
    ],
  })
  api.sessions.mockResolvedValue([
    { sessionId: "archived", title: "private", updatedAt: 9 },
    { sessionId: "side", title: "private", origin: "side", updatedAt: 8 },
    { sessionId: "child", title: "private", origin: "subagent", updatedAt: 7 },
    { sessionId: "companion", title: "private", internal: true, updatedAt: 6 },
    { sessionId: "blank", title: "private", blank: true, updatedAt: 5 },
    { sessionId: "saved", title: "Previous", updatedAt: 1 },
    { sessionId: "empty", title: "  ", updatedAt: 2 },
    { sessionId: "another", title: "Chosen password=private", updatedAt: 3 },
  ])
  native.ResolveHomeShortcut.mockResolvedValue("another")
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
  vi.spyOn(window, "addEventListener")
  vi.spyOn(document, "addEventListener")
})

afterEach(() => {
  expect(api.send).not.toHaveBeenCalled()
  expect(api.createNewChat).not.toHaveBeenCalled()
  for (const target of [window, document]) {
    for (const [type, listener, options] of vi.mocked(target.addEventListener).mock.calls)
      target.removeEventListener(type, listener, options)
  }
  Reflect.deleteProperty(navigator, "mediaDevices")
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  localStorage.clear()
  document.body.replaceChildren()
  delete window.dshHomeShortcut
})

it("冷启动待手动连接，最近项只来自可见列表并优先于上次会话", async () => {
  const selector = "a".repeat(64)
  window.dshHomeShortcut = "chat." + selector
  await import("./main")
  expect(api.connect).not.toHaveBeenCalled()
  await connect()
  expect(native.UpdateHomeShortcuts).not.toHaveBeenCalled()
  expect(native.ResolveHomeShortcut).not.toHaveBeenCalled()
  baseline()
  await tick()
  expect(native.UpdateHomeShortcuts).toHaveBeenCalledExactlyOnceWith("1", [
    { id: "another", title: "Chosen password=••••••" },
    { id: "empty", title: "未命名对话" },
  ])
  expect(native.ResolveHomeShortcut).toHaveBeenCalledExactlyOnceWith("1", selector)
  expect(api.watch.mock.calls.map(([id]) => id)).toEqual(["another"])
  api.sessions.mockRejectedValueOnce(new Error("offline"))
  list()
  await tick()
  expect(native.UpdateHomeShortcuts).toHaveBeenCalledOnce()
  tap("new")
  expect(title()).toBe("新对话")
  expect(input().value).toBe("new draft")
  expect(native.SpeechDictation).not.toHaveBeenCalled()
})

it("语音入口保留未提交连接和草稿，待前台及弹窗关闭后只检查听写能力", async () => {
  await import("./main")
  link().value = "unfinished"
  tap("voice")
  expect(link().value).toBe("unfinished")
  expect(native.SpeechDictation).not.toHaveBeenCalled()
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
  await connect()
  baseline()
  const dialog = document.createElement("dialog")
  document.body.append(dialog)
  dialog.showModal()
  hidden.mockReturnValue(false)
  document.dispatchEvent(new Event("visibilitychange"))
  await tick()
  expect(native.SpeechDictation).not.toHaveBeenCalled()
  dialog.close()
  await tick()
  expect(native.SpeechDictation).toHaveBeenCalledExactlyOnceWith("1", expect.any(String), "probe", "zh-CN")
  expect(document.querySelector("dialog[open]")?.textContent).toContain("开始本机听写")
  expect(input().value).toBe("new draft")
})

it("新操作使迟到回执失效，已归档或不同主机的条目不能打开", async () => {
  await import("./main")
  await connect()
  baseline()
  await tick()
  expect(title()).toBe("Previous")
  let finish!: (id: string) => void
  native.ResolveHomeShortcut.mockReturnValueOnce(new Promise(done => (finish = done)))
  const action = "chat." + "b".repeat(64)
  tap(action)
  await tick()
  tap("new")
  finish("another")
  await tick()
  expect(title()).toBe("新对话")
  for (const id of ["archived", ""]) {
    native.ResolveHomeShortcut.mockResolvedValueOnce(id)
    tap(action)
    await tick()
    expect(title()).toBe("新对话")
    expect(document.getElementById("notice")?.textContent).toContain("主机上找不到此对话")
  }
  expect(api.watch.mock.calls.map(([id]) => id)).toEqual(["saved"])
})

it("Android 发布三条最近对话，语音入口使用现有主机识别，不自动录音或发送", async () => {
  android.mockReturnValue(true)
  native.SpeechCatalog.mockResolvedValue({
    host: "Computer",
    generation: "1",
    catalog: {
      maxAudioBytes: 320044,
      maxDurationSeconds: 10,
      selection: { providerId: "local", language: "zh" },
      providers: [{ id: "local", name: "Local", location: "host-local", preparation: { phase: "ready" } }],
    },
  })
  const media = vi.fn()
  vi.stubGlobal("MediaRecorder", class {})
  vi.stubGlobal("AudioContext", class {})
  Object.defineProperty(navigator, "mediaDevices", { value: { getUserMedia: media }, configurable: true })
  window.dshHomeShortcut = "voice"
  await import("./main")
  expect(native.SpeechCatalog).not.toHaveBeenCalled()
  await connect()
  baseline()
  await tick()
  expect(native.UpdateHomeShortcuts).toHaveBeenCalledExactlyOnceWith("1", [
    { id: "another", title: "Chosen password=••••••" },
    { id: "empty", title: "未命名对话" },
    { id: "saved", title: "Previous" },
  ])
  expect(native.SpeechCatalog).toHaveBeenCalledOnce()
  expect(native.SpeechDictation).not.toHaveBeenCalled()
  expect(document.querySelector("dialog[open]")?.textContent).toContain("开始录音")
  expect(media).not.toHaveBeenCalled()
  expect(native.SpeechTranscribe).not.toHaveBeenCalled()
  expect(input().value).toBe("new draft")
})

it("Android 的主机未就绪时只展示语音设置提示", async () => {
  android.mockReturnValue(true)
  native.SpeechCatalog.mockResolvedValue({ host: "Computer", generation: "1", bridge: "disabled" })
  await import("./main")
  await connect()
  baseline()
  tap("voice")
  await tick()
  const content = document.querySelector("dialog[open]")?.textContent
  expect(content).toContain("当前主机没有就绪的识别服务")
  expect(content).not.toContain("开始录音")
  expect(native.SpeechDictation).not.toHaveBeenCalled()
  expect(native.SpeechTranscribe).not.toHaveBeenCalled()
})

it("Android 桌宠与桌面快捷项只响应最后一次点击", async () => {
  android.mockReturnValue(true)
  await import("./main")
  await connect()
  baseline()
  await tick()
  const petTap = () => events.get("pet:open")!({ data: { connection: "1", sessionID: "saved" } })
  let release!: (id: string) => void
  native.ResolveHomeShortcut.mockReturnValueOnce(new Promise(done => (release = done)))
  tap("chat." + "c".repeat(64))
  await tick()
  await petTap()
  release("another")
  await tick()
  expect(title()).toBe("Previous")
  api.promptConnection.mockReturnValueOnce(new Promise(done => (release = done)))
  const pending = petTap()
  tap("new")
  release("1")
  await pending
  expect(title()).toBe("新对话")
})
