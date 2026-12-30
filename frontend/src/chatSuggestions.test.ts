// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { FileClock } from "lucide"
import { Chat } from "./chat"
import { applyLanguage, languages, tr } from "./i18n"
import { Navigation } from "./navigation"
import { agentChat } from "./tools/agentChat"

const api = vi.hoisted(() => ({
  onChat: vi.fn(),
  watch: vi.fn(),
  unwatch: vi.fn(),
  loadDrafts: vi.fn(),
  saveDrafts: vi.fn(),
  saveLastSession: vi.fn(),
  createWithPreset: vi.fn(),
  promptConnection: vi.fn(),
  sendWithFiles: vi.fn(),
  create: vi.fn(),
  send: vi.fn(),
}))
const subscribe = vi.hoisted(() => vi.fn())
vi.mock("./api", () => ({ api, subscribe }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const preference = "dsh-go.chat-suggestions"
const cards = (root: HTMLElement) => [...root.querySelectorAll<HTMLButtonElement>(".chat-suggestions button")]
const editor = (root: HTMLElement) => root.querySelector("textarea")!
const agent = vi.fn()

function main() {
  const chat = new Chat(vi.fn(), vi.fn(), vi.fn())
  document.body.append(chat.root)
  return chat
}

function external(draft = "") {
  const root = document.createElement("main")
  document.body.append(root)
  const session = agentChat(
    root,
    { key: "peer/session", instanceId: "live", capabilities: {}, backendId: "test", events: [] },
    vi.fn(),
    { agent, onAgent: vi.fn(), peer: "peer" },
    { backends: [], draft, handoff: vi.fn() },
  )
  return { root, ...session }
}

function settings() {
  const tools = [{ id: "replay", label: tr("预览"), group: tr("个性化"), icon: FileClock, mount: vi.fn() }]
  const nav = new Navigation(tools, document.createElement("section"), vi.fn(), vi.fn(), vi.fn(), true)
  nav.setHost("")
  nav.allTools()
  const toggle = document.querySelector<HTMLButtonElement>('.tool-grid [role="switch"]')!
  return {
    toggle,
    close() {
      document.querySelector("dialog")!.close()
      nav.destroy()
    },
  }
}

beforeEach(() => {
  subscribe.mockImplementation(() => vi.fn())
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener: vi.fn() }))
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe() {}
    },
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
  vi.clearAllMocks()
  document.body.replaceChildren()
  localStorage.clear()
})

it("主聊天与 Agent 的六语建议只填可编辑草稿，不自动发出", async () => {
  const chat = main()
  for (const code of Object.keys(languages)) {
    await applyLanguage(code)
    chat.relabel()
    const peer = external()
    for (const [root, title] of [
      [chat.root, tr("看看工作区")],
      [peer.root, tr("讲讲这个项目")],
    ] as const) {
      const input = editor(root)
      const choices = cards(root)
      expect(choices).toHaveLength(4)
      expect(choices[0].textContent).toContain(title)
      for (const choice of choices) {
        input.value = ""
        input.dispatchEvent(new Event("input"))
        choice.click()
        expect(input.value).toBe(choice.title)
        expect(input.selectionStart).toBe(input.value.length)
        expect(input.selectionEnd).toBe(input.value.length)
        expect(document.activeElement).toBe(input)
      }
    }
    peer.dispose()
    peer.root.remove()
  }
  await applyLanguage("zh")
  expect(agent).not.toHaveBeenCalled()
  expect(api.create).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
})

it("等草稿恢复后追加，保留工作区与预设，主动提交才创建对话", async () => {
  const chat = main()
  const setup = { preset: "writer" }
  api.loadDrafts.mockResolvedValue({ scope: "owner", texts: [{ id: "", text: "草稿", setup }] })
  api.createWithPreset.mockResolvedValue("new")
  api.promptConnection.mockResolvedValue("origin")
  chat.setWorkspace("space-id", "project")
  chat.bindDrafts(true)
  const pick = cards(chat.root)[0]
  expect(pick.matches(":disabled")).toBe(true)
  pick.click()
  await chat.resumeDrafts()
  const input = editor(chat.root)
  expect(input.value).toBe("草稿")
  pick.click()
  const text = "草稿\n看看工作区里现在有哪些文件和项目，简单介绍一下。"
  expect(input.value).toBe(text)
  await chat.flushDrafts()
  expect(api.saveDrafts).toHaveBeenCalledWith("owner", [{ id: "", text, setup }])
  expect(api.createWithPreset).not.toHaveBeenCalled()
  expect(api.sendWithFiles).not.toHaveBeenCalled()
  input.form!.requestSubmit()
  await vi.waitFor(() => expect(api.sendWithFiles).toHaveBeenCalledOnce())
  expect(api.createWithPreset).toHaveBeenCalledWith("origin", "", "space-id", "writer")
  expect(api.sendWithFiles).toHaveBeenCalledWith("origin", "new", text, expect.any(String), [], [])
  expect(cards(chat.root)).toHaveLength(0)
  pick.click()
  expect(input.value).toBe("")
  chat.reset()
})

it("旧入口不能污染其他会话，Agent 转交文字保留，活动或已有记录时收起", () => {
  const chat = main()
  const old = cards(chat.root)[0]
  chat.open("other")
  expect(cards(chat.root)).toHaveLength(0)
  old.click()
  expect(editor(chat.root).value).toBe("")
  chat.open("")
  old.click()
  expect(editor(chat.root).value).toBe("")
  const peer = external("保留交接")
  const pick = cards(peer.root)[1]
  pick.click()
  const expected = "保留交接\n" + pick.title
  expect(editor(peer.root).value).toBe(expected)
  peer.apply({ events: [], instanceId: "live", activeTurn: { turnToken: 1 } })
  expect(cards(peer.root)).toHaveLength(0)
  pick.click()
  expect(editor(peer.root).value).toBe(expected)
  peer.apply({ events: [{ type: "user.message", id: "q", text: "hi" }] })
  expect(cards(peer.root)).toHaveLength(0)
  peer.dispose()
})

it("离线开关同步现有入口与新会话，拒写或回读不符时保留当前设置", () => {
  const chat = main()
  const ui = settings()
  expect(ui.toggle.getAttribute("aria-checked")).toBe("true")
  ui.toggle.click()
  expect(localStorage.getItem(preference)).toBe("false")
  expect(chat.root.querySelector<HTMLFieldSetElement>(".chat-suggestions")!.hidden).toBe(true)
  ui.close()
  const peer = external()
  expect(peer.root.querySelector<HTMLFieldSetElement>(".chat-suggestions")!.hidden).toBe(true)
  const next = settings()
  expect(next.toggle.getAttribute("aria-checked")).toBe("false")
  vi.spyOn(Storage.prototype, "setItem")
    .mockImplementationOnce(() => {
      throw new Error("private")
    })
    .mockImplementationOnce(() => {})
  for (let i = 0; i < 2; i++) {
    next.toggle.click()
    expect(document.querySelector("dialog .problem")?.textContent).toBe(tr("无法确认聊天建议设置已保存，请重试。"))
    expect(next.toggle.getAttribute("aria-checked")).toBe("false")
  }
  next.toggle.click()
  expect(document.querySelector("dialog .problem")).toBeNull()
  for (const source of [chat.root, peer.root])
    expect(source.querySelector<HTMLFieldSetElement>(".chat-suggestions")!.hidden).toBe(false)
  next.close()
  peer.dispose()
})

it("新对话按主机推荐插入到选区后，保留草稿设置，切换会话后回收", async () => {
  const chat = main()
  const setup = { preset: "writer" }
  api.promptConnection.mockResolvedValue("current")
  api.loadDrafts.mockResolvedValue({ scope: "owner", texts: [{ id: "", text: "先检查", setup }] })
  chat.bindDrafts(true)
  await chat.resumeDrafts()
  const [method, args, push] = subscribe.mock.calls[0]
  expect([method, args]).toEqual(["chatStarters", { connection: "current" }])
  const input = editor(chat.root)
  input.setSelectionRange(0, 1)
  push([{ title: "写测试", subtitle: "保留原有数据", text: "打个样" }])
  const [pick] = cards(chat.root)
  expect(pick.textContent).toBe("写测试保留原有数据")
  expect(input.value).toBe("先检查")
  pick.click()
  expect(input.value).toBe("先 打个样 检查")
  expect(input.selectionStart).toBe(6)
  expect(document.activeElement).toBe(input)
  await chat.flushDrafts()
  expect(api.saveDrafts).toHaveBeenCalledWith("owner", [{ id: "", text: input.value, setup }])
  expect(api.createWithPreset).not.toHaveBeenCalled()
  expect(api.create).not.toHaveBeenCalled()
  expect(api.sendWithFiles).not.toHaveBeenCalled()
  expect(api.send).not.toHaveBeenCalled()
  chat.open("other")
  expect(subscribe.mock.results[0].value).toHaveBeenCalledOnce()
  push([{ title: "迟到", text: "旧主机" }])
  pick.click()
  expect(cards(chat.root)).toHaveLength(0)
  expect(input.value).toBe("")
  chat.reset()
})
