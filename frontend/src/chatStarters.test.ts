// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { ChatStarters } from "./chatStarters"
import { chatSuggestionsSwitch } from "./chatSuggestions"
import { applyLanguage, languages, tr } from "./i18n"

const api = vi.hoisted(() => ({ promptConnection: vi.fn() }))
const subscribe = vi.hoisted(() => vi.fn())
vi.mock("./api", () => ({ api, subscribe }))

const insert = vi.fn()
const choice = [
  { title: "<em>建议</em>", subtitle: "查看", text: "只填入草稿" },
  { title: "另一个", text: "其他" },
]
let starters: ChatStarters
let welcome: HTMLElement
const buttons = () => welcome.querySelectorAll("button")
const last = () => subscribe.mock.calls.at(-1)!
const attach = async () => {
  starters.bind("", Promise.resolve())
  await Promise.resolve()
}

beforeEach(() => {
  document.body.innerHTML = '<div id="notice"></div>'
  welcome = document.createElement("section")
  document.body.append(welcome)
  starters = new ChatStarters(welcome, insert)
  api.promptConnection.mockResolvedValue("current")
  subscribe.mockImplementation(() => vi.fn())
})
afterEach(async () => {
  starters.bind("closed")
  document.body.replaceChildren()
  localStorage.clear()
  vi.restoreAllMocks()
  vi.resetAllMocks()
  await applyLanguage("zh")
})

it("不连接主机时保留内置建议，草稿回读之前不可点击主机建议", async () => {
  starters.bind("")
  buttons()[0].click()
  expect(buttons()).toHaveLength(4)
  expect(insert).toHaveBeenCalledExactlyOnceWith(buttons()[0].title, false)
  expect(api.promptConnection).not.toHaveBeenCalled()
  insert.mockClear()
  let restore!: () => void
  starters.bind("", new Promise<void>(resolve => (restore = resolve)))
  await Promise.resolve()
  const push = last()[2]
  push(choice)
  expect(buttons()).toHaveLength(2)
  expect(buttons()[0].matches(":disabled")).toBe(true)
  buttons()[0].click()
  expect(insert).not.toHaveBeenCalled()
  restore()
  await Promise.resolve()
  buttons()[0].click()
  expect(insert).toHaveBeenCalledExactlyOnceWith(choice[0].text, true)
})

it("六语显示可访问的主机来源和草稿语义，不读取 HTML 或把正文放到标题中", async () => {
  for (const code of Object.keys(languages)) {
    await applyLanguage(code)
    await attach()
    last()[2](choice)
    const first = buttons()[0]
    expect(welcome.querySelector("legend")!.textContent).toBe(tr("主机快捷文本"))
    expect(first.querySelector("em")).toBeNull()
    expect(first.title).toBe(tr("将“{0}”插入草稿，不会发送", choice[0].title))
    expect(first.getAttribute("aria-label")).toBe(first.title + " · 查看")
    expect(buttons()[1].querySelector("small")).toBeNull()
    expect(welcome.innerHTML).not.toContain(choice[0].text)
    insert.mockReturnValueOnce(false)
    first.click()
    expect(document.getElementById("notice")!.textContent).toBe(
      tr("输入框正忙或正在编辑命令，无法插入快捷文本。"),
    )
  }
})

it("旧连接和离线结果不能接管新入口，文件清空或拒读时恢复默认", async () => {
  let release!: (connection: string) => void
  api.promptConnection.mockReturnValueOnce(new Promise(resolve => (release = resolve)))
  await attach()
  await attach()
  release("old")
  await Promise.resolve()
  expect(subscribe).toHaveBeenCalledOnce()
  expect(last()[1]).toEqual({ connection: "current" })
  const [, , push, fail] = last()
  push(choice)
  const old = buttons()[0]
  push([])
  expect(buttons()).toHaveLength(4)
  old.click()
  push(choice)
  fail("not for display")
  push(choice)
  expect(welcome.textContent).not.toContain("not for display")
  expect(buttons()).toHaveLength(4)
  await attach()
  last()[2](choice)
  last()[5]()
  expect(buttons()).toHaveLength(4)
  api.promptConnection.mockRejectedValueOnce(new Error("offline"))
  await attach()
  expect(buttons()).toHaveLength(4)
  expect(insert).not.toHaveBeenCalled()
})

it("关闭聊天建议或进入后台不继续监听和接收，恢复时重新核对代次", async () => {
  localStorage.setItem("dsh-go.chat-suggestions", "false")
  const toggle = chatSuggestionsSwitch(document.createElement("dialog"))
  await attach()
  expect(api.promptConnection).not.toHaveBeenCalled()
  toggle.click()
  await Promise.resolve()
  const push = last()[2]
  push(choice)
  const inactive = buttons()[0]
  toggle.click()
  expect(subscribe.mock.results[0].value).toHaveBeenCalledOnce()
  push(choice)
  inactive.click()
  expect(welcome.querySelector("fieldset")!.hidden).toBe(true)
  expect(welcome.textContent).not.toContain(choice[0].title)
  toggle.click()
  await Promise.resolve()
  last()[2](choice)
  const visibility = vi.spyOn(document, "hidden", "get").mockReturnValue(true)
  document.dispatchEvent(new Event("visibilitychange"))
  expect(subscribe.mock.results[1].value).toHaveBeenCalledOnce()
  expect(buttons()).toHaveLength(4)
  expect(insert).not.toHaveBeenCalled()
  api.promptConnection.mockResolvedValue("new")
  visibility.mockReturnValue(false)
  document.dispatchEvent(new Event("visibilitychange"))
  await Promise.resolve()
  expect(last()[1]).toEqual({ connection: "new" })
})
