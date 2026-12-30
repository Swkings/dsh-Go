// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { agentChat } from "./agentChat"
import { terminal } from "./terminal"

const api = vi.hoisted(() => ({ promptConnection: vi.fn(), sessions: vi.fn(), terminalInput: vi.fn() }))
const rpc = vi.hoisted(() => vi.fn())
const subscribe = vi.hoisted(() => vi.fn())
const xterm = vi.hoisted(() => ({ key: (data: string) => {}, write: vi.fn(), dispose: vi.fn() }))
vi.mock("../api", () => ({ api, rpc, subscribe, agent: vi.fn(), onAgent: vi.fn() }))
vi.mock("@xterm/xterm", () => ({
  Terminal: class {
    options = { disableStdin: true }
    element!: HTMLElement
    loadAddon() {}
    open(panel: HTMLElement) {
      this.element = panel
    }
    focus() {}
    onData(key: typeof xterm.key) {
      xterm.key = key
      return { dispose: vi.fn() }
    }
    write = xterm.write
    dispose = xterm.dispose
  },
}))
vi.mock("@xterm/addon-fit", () => ({ FitAddon: class {} }))

let root: HTMLElement
let dispose: ReturnType<typeof terminal.mount>
let entries: { id: string; title: string }[]
const env = { cwd: "/work", maxCols: 72, maxRows: 22, maxInputBytes: 4, maxBufferedBytes: 100, scrollback: 42 }
const button = (label: string, parent: ParentNode = document) => {
  const match = [...parent.querySelectorAll("button")].find(b => b.textContent === label)
  expect(match, label).toBeDefined()
  return match!
}
const panel = () => document.querySelector<HTMLDialogElement>("dialog.host-terminal[open]")!
async function click(label: string, parent: ParentNode = document) {
  button(label, parent).click()
  await vi.dynamicImportSettled()
}

beforeEach(() => {
  vi.resetAllMocks()
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  vi.stubGlobal("ResizeObserver", class { observe() {} disconnect() {} })
  entries = []
  document.body.innerHTML = '<div id="notice"></div><main></main>'
  root = document.querySelector("main")!
  api.promptConnection.mockResolvedValue("17")
  api.sessions.mockResolvedValue([])
  api.terminalInput.mockResolvedValue(undefined)
  subscribe.mockImplementation(() => vi.fn())
  rpc.mockImplementation(async (op, args) => {
    switch (op) {
      case "hostTerminal/capabilities":
        return { hostTerminal: true }
      case "hostTerminal/environment":
      case "terminal/environment":
        return env
      case "terminal/shells":
        return [{ name: "sh", path: "/bin/sh" }]
      case "hostTerminal/list":
      case "terminal/list":
        return entries
      case "terminal/create":
      case "hostTerminal/create": {
        const tty = { id: args.request.id, title: "shell" }
        entries.push(tty)
        return tty
      }
      case "hostTerminal/rename":
        entries[0].title = args.title
        return
      case "hostTerminal/close":
        entries = []
        return
      default:
        throw new Error("unexpected call")
    }
  })
})

afterEach(() => {
  dispose?.()
  dispose = undefined
  document.body.replaceChildren()
  vi.unstubAllGlobals()
  vi.unstubAllEnvs()
})

async function mount(sessionID?: string) {
  dispose = terminal.mount(root, { sessionID, notify: vi.fn() } as unknown as ToolContext)
  await vi.dynamicImportSettled()
}

it("鸿蒙引擎明确无 PTY 时不再列出、新建或附着终端", async () => {
  vi.stubEnv("MODE", "ohos")
  api.sessions.mockResolvedValue([{ sessionId: "conversation" }])
  rpc.mockResolvedValueOnce({ ptyUnsupported: true })
  await mount("conversation")
  expect(root.textContent).toContain("这个引擎没有交互终端")
  expect(rpc.mock.calls).toEqual([["terminal/capabilities", { connection: "17" }]])
  expect(api.sessions).not.toHaveBeenCalled()
  expect(root.querySelector("button")).toBeNull()
  expect(subscribe).not.toHaveBeenCalled()
})

it("鸿蒙访问支持 PTY 或无能力声明的电脑时仍能使用会话终端", async () => {
  vi.stubEnv("MODE", "ohos")
  api.sessions.mockResolvedValue([{ sessionId: "conversation" }])
  rpc.mockResolvedValueOnce({ ptyUnsupported: false })
  await mount("conversation")
  expect(rpc).toHaveBeenCalledWith("terminal/capabilities", { connection: "17" })
  await click("新建终端")
  expect(subscribe.mock.calls.map(([op]) => op)).toEqual(["terminal/retain", "terminal/attach"])
})

it("离开鸿蒙终端页后丢弃旧主机的能力回执", async () => {
  vi.stubEnv("MODE", "ohos")
  let finish!: (value: { ptyUnsupported: boolean }) => void
  rpc.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  await mount("conversation")
  expect(api.sessions).not.toHaveBeenCalled()
  dispose?.()
  finish({ ptyUnsupported: false })
  await vi.dynamicImportSettled()
  expect(api.sessions).not.toHaveBeenCalled()
  expect(rpc).toHaveBeenCalledTimes(1)
})

it("无会话时仅手动新建或选择主机终端；跟随保持顺序，关闭面板仅解除订阅", async () => {
  await mount()
  expect(rpc.mock.calls.map(([op]) => op)).toEqual(["hostTerminal/capabilities"])
  await click("主机终端")
  expect(panel().textContent).toContain("/work")
  expect(subscribe).not.toHaveBeenCalled()
  await click("新建终端", panel())
  const id = entries[0].id
  expect(rpc).toHaveBeenCalledWith("hostTerminal/create", { connection: "17", request: { id, cols: 72, rows: 22 } })
  expect(subscribe.mock.calls.map(([op, args]) => [op, args])).toEqual([
    ["hostTerminal/retain", { connection: "17", id }],
    ["hostTerminal/follow", { connection: "17", id }],
  ])
  const [, , emit, , streamID] = subscribe.mock.calls[1]
  const info = { id, state: "running" }
  emit({ type: "snapshot", info, sequence: 10, screen: "ready", writable: true })
  expect(xterm.write).toHaveBeenCalledWith("ready")
  expect(api.terminalInput).not.toHaveBeenCalled()
  xterm.key("abcdef")
  expect(api.terminalInput.mock.calls).toEqual([[streamID, { type: "write", data: "abcd", sequence: 1 }]])
  emit({ type: "ack", sequence: 1 })
  expect(api.terminalInput).toHaveBeenLastCalledWith(streamID, { type: "write", data: "ef", sequence: 2 })
  emit({ type: "state", info, writable: false })
  xterm.key("x")
  expect(api.terminalInput).toHaveBeenCalledTimes(2)
  panel().close()
  expect(xterm.dispose).toHaveBeenCalledOnce()
  for (const sub of subscribe.mock.results) expect(sub.value).toHaveBeenCalledOnce()
  await click("主机终端")
  expect(subscribe).toHaveBeenCalledTimes(2)
  const select = panel().querySelector("select")!
  select.value = id
  select.dispatchEvent(new Event("change"))
  await vi.dynamicImportSettled()
  expect(subscribe).toHaveBeenCalledTimes(4)
  await click("改名", panel())
  document.querySelector<HTMLInputElement>("dialog input")!.value = "renamed"
  await click("保存")
  expect(panel().querySelector("select")!.selectedOptions[0].text).toBe("renamed")
  await click("结束进程", panel())
  await click("取消")
  expect(entries).toHaveLength(1)
  await click("结束进程", panel())
  await click("确定")
  expect(entries).toHaveLength(0)
  expect(panel().textContent).toContain("当前主机还没有终端")
})

it("会话终端仍使用该会话的 Shell、retain 和双工 attach", async () => {
  api.sessions.mockResolvedValue([{ sessionId: "conversation", title: "Demo" }])
  await mount("conversation")
  await click("新建终端")
  const id = entries[0].id
  expect(rpc).toHaveBeenCalledWith("terminal/create", {
    agentId: "conversation",
    request: { id, cols: 72, rows: 22, shellPath: "/bin/sh" },
  })
  expect(subscribe.mock.calls.map(([op, args]) => [op, args])).toEqual([
    ["terminal/retain", { sessionId: "conversation", id }],
    ["terminal/attach", { agentId: "conversation", id }],
  ])
})

it("仅明确声明能力才显示主机入口", async () => {
  rpc.mockResolvedValue({ hostTerminal: "yes" })
  await mount()
  expect(root.textContent).not.toContain("主机终端")
  expect(subscribe).not.toHaveBeenCalled()
})

it("退出时迟到的能力结果与新建回执不能重开终端", async () => {
  let done!: (value: { hostTerminal: boolean }) => void
  rpc.mockReturnValueOnce(new Promise(resolve => (done = resolve)))
  await mount()
  dispose?.()
  done({ hostTerminal: true })
  await vi.dynamicImportSettled()
  expect(root.textContent).not.toContain("主机终端")
  root.replaceChildren()
  await mount()
  await click("主机终端")
  let finish!: (value: { id: string }) => void
  rpc.mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  await click("新建终端")
  const id = rpc.mock.calls.at(-1)![1].request.id
  dispose?.()
  finish({ id })
  await vi.dynamicImportSettled()
  expect(panel()).toBeNull()
  expect(subscribe).not.toHaveBeenCalled()
  expect(rpc.mock.calls.at(-1)![0]).toBe("hostTerminal/create")
})

it.each([undefined, "paired"])("只从本机 Agent 的同主机终端传递目录，不借用已有草稿或发送命令 (%s)", async peer => {
  const cwd = "/example/folder with spaces"
  const chat = agentChat(
    root,
    { key: "one", backendId: "example", cwd, capabilities: {}, events: [] },
    vi.fn(),
    { agent: vi.fn(), onAgent: vi.fn(), peer },
    { backends: [], handoff: vi.fn(), draft: "unfinished message" },
  )
  dispose = chat.dispose
  await vi.dynamicImportSettled()
  if (peer) {
    expect(api.promptConnection).not.toHaveBeenCalled()
    expect(root.textContent).not.toContain("主机终端")
    return
  }
  expect(rpc.mock.calls).toEqual([["hostTerminal/capabilities", { connection: "17", localOnly: true }]])
  await click("主机终端")
  expect(panel().textContent).toContain(cwd)
  await click("新建终端")
  expect(rpc).toHaveBeenCalledWith("hostTerminal/create", {
    connection: "17",
    request: { id: entries[0].id, cols: 72, rows: 22, cwd },
  })
  expect(api.terminalInput).not.toHaveBeenCalled()
  panel().close()
  expect(root.querySelector("textarea")!.value).toBe("unfinished message")
})

it("主机拒绝创建或未确认新 ID 时不附着、不重试，也不展示服务器原文", async () => {
  await mount()
  await click("主机终端")
  rpc.mockRejectedValueOnce(new Error("terminal/limit-reached: private directory"))
  await click("新建终端")
  expect(panel().textContent).toContain("数量已达上限")
  expect(panel().textContent).not.toContain("private directory")
  rpc.mockResolvedValueOnce({ id: "unexpected" })
  await click("新建终端")
  expect(panel().textContent).toContain("主机未确认")
  expect(subscribe).not.toHaveBeenCalled()
  expect(rpc.mock.calls.filter(([op]) => op === "hostTerminal/create")).toHaveLength(2)
})
