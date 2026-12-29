// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { Laptop } from "lucide"
import { restoreChatTextSize, showChatTextSize } from "./chatTextSize"
import { applyLanguage, languages, tr } from "./i18n"
import { Navigation } from "./navigation"

const preference = "dsh-go.chat-text-scale"
const scale = (node = document.documentElement) => node.style.getPropertyValue("--chat-text-scale")

beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener: vi.fn() }))
  document.body.innerHTML = '<div id="notice" role="status"></div>'
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  document.body.replaceChildren()
  document.documentElement.removeAttribute("style")
  localStorage.clear()
})

function editor(dialog = showChatTextSize()) {
  const input = dialog.querySelector("input")!
  const save = dialog.querySelector<HTMLButtonElement>(".primary")!
  function type(text: string) {
    input.value = text
    input.dispatchEvent(new Event("input"))
  }
  return { dialog, input, save, type }
}

it("本机缩放比例启动时生效，越界和损坏值回落默认，不重写原值", () => {
  for (const size of ["0.5", "0.9", "1.15", "1.3", "2", "0.499", "2.01", "NaN", "Infinity", "0x1", "1e0"]) {
    localStorage.setItem(preference, size)
    restoreChatTextSize()
    const factor = ["0.5", "0.9", "1.15", "1.3", "2"].includes(size) ? size : "1"
    expect(scale()).toBe(factor)
    const { dialog, input } = editor()
    expect(input.value).toBe(String(Number(factor) * 16))
    expect(localStorage.getItem(preference)).toBe(size)
    dialog.close()
  }
})

it("表达式、非数字和越界值不能提交，支持两端值与小数", () => {
  const { input, type, save, dialog } = editor()
  expect(input.inputMode).toBe("decimal")
  expect(input.getAttribute("aria-describedby")).toBe(dialog.querySelector(".muted")!.id)
  for (const invalid of ["", "bad", "21..5", "1e1", "NaN", "Infinity", "7.99", "32.01", "8."]) {
    type(invalid)
    expect(input.getAttribute("aria-invalid")).toBe("true")
    expect(save.disabled).toBe(true)
    save.click()
    expect(localStorage.getItem(preference)).toBeNull()
  }
  for (const valid of ["8", "9.5", "32"]) {
    type(valid)
    expect(input.getAttribute("aria-invalid")).toBe("false")
    expect(save.disabled).toBe(false)
  }
  save.click()
  expect(scale()).toBe("2")
  expect(localStorage.getItem(preference)).toBe("2")
})

it("本地预览、恢复默认和取消都不改原字号，保存小数后重新打开回读", () => {
  restoreChatTextSize()
  const { type, dialog, input } = editor()
  expect(input.value).toBe("16")
  expect(input.selectionEnd).toBe(2)
  type(" 20.75 ")
  input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", isComposing: true }))
  expect(scale(dialog.querySelector<HTMLElement>(".chat-size-preview")!)).toBe(String(20.75 / 16))
  expect(scale()).toBe("1")
  expect(localStorage.getItem(preference)).toBeNull()
  input.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }))
  expect(dialog.open).toBe(false)
  expect(localStorage.getItem(preference)).toBe(String(20.75 / 16))
  expect(document.getElementById("notice")!.textContent).toContain("20.75")
  for (const commit of [false, true]) {
    const page = editor()
    expect(page.input.value).toBe("20.75")
    page.dialog.querySelector<HTMLButtonElement>(".chat-size-fields button")!.click()
    expect(page.input.value).toBe("16")
    expect(scale()).toBe(String(20.75 / 16))
    page.dialog.querySelectorAll<HTMLButtonElement>(".actions button")[commit ? 1 : 0].click()
    expect(localStorage.getItem(preference)).toBe(commit ? "1" : String(20.75 / 16))
  }
  expect(scale()).toBe("1")
})

it("拒绝写入或回读不符时保留输入和旧显示，不泄露底层错误", () => {
  restoreChatTextSize()
  const { dialog, type, input, save } = editor()
  type("24")
  const store = vi.spyOn(Storage.prototype, "setItem")
  store.mockImplementationOnce(() => {
    throw Error("private")
  }).mockImplementationOnce(() => {})
  for (let i = 0; i < 2; i++) {
    save.click()
    expect(dialog.open).toBe(true)
    expect(input.value).toBe("24")
    expect(dialog.querySelector('[role="alert"]')!.textContent).toBe(tr("无法确认字号已保存，请重试。"))
    expect(scale()).toBe("1")
  }
  save.click()
  expect(scale()).toBe("1.5")
})

it("字号变化后底部继续跟随，正在阅读的消息位置不跳动", () => {
  restoreChatTextSize()
  const chat = document.createElement("div")
  const replay = document.createElement("div")
  chat.className = "chat-scroll"
  replay.className = "replay-body"
  document.body.append(chat, replay)
  for (const log of [chat, replay]) {
    Object.defineProperties(log, {
      clientHeight: { value: 200 },
      scrollHeight: { get: () => 800 * Number(scale()) },
    })
  }
  chat.scrollTop = 600
  replay.scrollTop = 240
  const row = document.createElement("article")
  row.className = "replay-row"
  replay.append(row)
  row.getBoundingClientRect = () => new DOMRect(0, 220 * Number(scale()) - replay.scrollTop, 100, 100)
  const { type, save } = editor()
  type("24")
  save.click()
  expect(chat.scrollTop).toBe(1200)
  expect(row.getBoundingClientRect().top).toBe(-20)
})

it("六语离线入口不跳转页面，切走时取消预览", async () => {
  const open = vi.fn()
  const tools = [{ id: "replay", group: tr("个性化"), icon: Laptop, label: "Replay", mount: vi.fn() }]
  localStorage.setItem(preference, "1.25")
  for (const code of Object.keys(languages)) {
    await applyLanguage(code)
    tools[0].group = tr("个性化")
    const nav = new Navigation(tools, document.createElement("section"), open, vi.fn(), vi.fn(), true)
    nav.setHost("")
    expect(scale()).toBe("1.25")
    nav.allTools()
    const entry = document.querySelector<HTMLButtonElement>(".tool-grid button:last-child")!
    expect(entry.textContent).toBe(tr("对话字号") + "20")
    entry.click()
    const { dialog, type, input } = editor(document.querySelector<HTMLDialogElement>(".chat-size-dialog")!)
    expect(dialog.getAttribute("aria-label")).toBe(tr("对话字号"))
    expect(input.value).toBe("20")
    type("32")
    expect(open).not.toHaveBeenCalled()
    nav.select("chat")
    expect(dialog.open).toBe(false)
    expect(scale()).toBe("1.25")
    nav.destroy()
  }
  await applyLanguage("zh")
})
