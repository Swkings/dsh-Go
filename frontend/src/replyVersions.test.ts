// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import type { Message } from "./api"
import { ChatHistory } from "./chatHistory"
import { applyLanguage, languages, tr } from "./i18n"
import { ReplyVersions, replyAnchors } from "./replyVersions"

vi.mock("./api", () => ({ api: {} }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const prompt: Message = { role: "user", text: "原问题", seq: 23 }
const reply: Message = { role: "assistant", text: "回答", seq: 29, forkSeq: 30 }
const versions = [
  { sessionId: "parent", promptSeq: 23 },
  { sessionId: "first-child", promptSeq: 24 },
  { sessionId: "recent-extension", promptSeq: 26 },
]
const selection = { index: 0, versions, hasEdits: false }
const choices = new Map([[23, selection]])

function mount(messages = [prompt, reply]) {
  const history = new ChatHistory(
    document.createElement("div"),
    document.createElement("button"),
    vi.fn(),
    vi.fn(),
  )
  document.body.append(history.root)
  history.clear("parent")
  history.snapshot({ type: "snapshot", sessionId: "parent", scope: "scope", messages })
  const open = vi.fn()
  const picker = new ReplyVersions(history.root, open)
  const group = (seq: number) =>
    history.root.querySelector<HTMLElement>('[data-seq="' + seq + '"] .reply-versions')
  return { history, picker, group, open }
}

afterEach(async () => {
  document.body.replaceChildren()
  await applyLanguage("zh")
})

it("只显示属于已载入提问的多个有效版本", () => {
  const { history, picker } = mount()
  for (const map of [
    new Map(),
    new Map([[22, selection]]),
    new Map([[23, { ...selection, versions: versions.slice(0, 1) }]]),
    new Map([[23, { ...selection, index: 3 }]]),
  ]) {
    picker.update(history.messages, map)
    expect(history.root.querySelector(".reply-versions")).toBeNull()
  }
})

it("纯重答从提问移到最后一个已完成回答，改问仍放在提问下", () => {
  const { history, picker, group, open } = mount([
    { ...reply, seq: 10, forkSeq: 11 },
    prompt,
    { ...reply, seq: 25, forkSeq: undefined },
    { role: "tool", text: "ok", seq: 26 },
    { ...reply, forkSeq: undefined },
  ])
  picker.update(history.messages, choices)
  expect(group(23)?.textContent).toBe("1/3")
  const old = group(23)!.querySelectorAll("button")[1]
  history.finish(reply)
  history.append({ ...prompt, seq: 31 })
  history.append({ ...reply, seq: 35, forkSeq: 36 })
  expect(replyAnchors(history.messages)).toEqual(
    new Map([
      [23, 29],
      [31, 35],
    ]),
  )
  picker.update(history.messages, new Map([...choices, [31, { ...selection, hasEdits: true }]]))
  old.click()
  expect(open).not.toHaveBeenCalled()
  expect(group(23)).toBeNull()
  expect(group(29)?.textContent).toBe("1/3")
  expect(group(35)).toBeNull()
  group(31)!.querySelectorAll("button")[1].click()
  expect(open).toHaveBeenCalledExactlyOnceWith({ ...versions[1], afterReply: false })
})

it("按版本序号切换到真实延续分支和目标提问，不把会话 ID 放进界面", () => {
  const { history, picker, group, open } = mount()
  picker.update(history.messages, choices)
  const [left, right] = group(29)!.querySelectorAll("button")
  expect(left.disabled).toBe(true)
  right.focus()
  picker.update(history.messages, choices)
  expect(document.activeElement).toBe(right)
  expect(history.root.querySelectorAll(".reply-versions")).toHaveLength(1)
  right.click()
  expect(open).toHaveBeenCalledExactlyOnceWith({ ...versions[1], afterReply: true })
  picker.update(history.messages, new Map([[23, { ...selection, index: 1 }]]))
  expect(group(29)?.textContent).toBe("2/3")
  expect(group(29)?.outerHTML).not.toContain("recent-extension")
  right.click()
  expect(open).toHaveBeenLastCalledWith({ ...versions[2], afterReply: true })
  picker.update(history.messages, new Map([[23, { ...selection, index: 2 }]]))
  expect(right.disabled).toBe(true)
  left.click()
  expect(open).toHaveBeenLastCalledWith({ ...versions[1], afterReply: true })
})

it("页面退出、取消订阅和移除关系后不接受旧按钮操作", () => {
  const { history, picker, group, open } = mount()
  picker.update(history.messages, choices)
  const next = group(29)!.querySelectorAll("button")[1]
  history.root.hidden = true
  next.click()
  history.root.hidden = false
  picker.reset()
  next.click()
  expect(group(29)).toBeNull()
  picker.update(history.messages, choices)
  picker.update(history.messages, new Map())
  expect(group(29)).toBeNull()
  expect(open).not.toHaveBeenCalled()
})

it("按钮与版本号的无障碍名称随界面语言更新", async () => {
  const { history, picker, group } = mount()
  for (const lang of Object.keys(languages)) {
    await applyLanguage(lang)
    picker.update(history.messages, choices)
    const root = group(29)!
    expect(root.getAttribute("role")).toBe("group")
    expect(root.getAttribute("aria-label")).toBe(tr("回答版本 {0}/{1}", 1, 3))
    expect([...root.querySelectorAll("button")].map(b => b.getAttribute("aria-label"))).toEqual([
      tr("上一版回答"),
      tr("下一版回答"),
    ])
  }
})
