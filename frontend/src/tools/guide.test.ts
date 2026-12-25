// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { guide } from "./guide"
import { location, readGuide, search } from "./guideData"

const usePrompt = vi.fn()
let root: HTMLElement
let dispose: void | (() => void)
const q = <T extends HTMLElement>(css: string) => document.querySelector<T>(css)!
const keys = (text: string) => [...document.querySelectorAll("button")].find(e => e.textContent === text)!
const select = () => q<HTMLSelectElement>(".guide-article select")
const choose = (input: HTMLSelectElement, value: string) => {
  input.value = value
  input.dispatchEvent(new Event("change"))
}
function topic(title: string) {
  const entry = [...select().options].find(o => o.textContent === title)!
  choose(select(), entry.value)
}
async function mount(connected = true) {
  dispose = guide.mount(root, { connected, usePrompt } as unknown as ToolContext)
  await vi.dynamicImportSettled()
}
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
beforeEach(() => {
  usePrompt.mockReset()
  root = document.createElement("section")
  document.body.replaceChildren(root)
})
afterEach(() => {
  dispose?.()
  dispose = undefined
  document.body.replaceChildren()
})

it.each([false, true])(
  "reads the full offline guide with working local references in both languages (Harmony %s)",
  harmony => {
    const zh = readGuide("zh", harmony)
    const en = readGuide("ja", harmony)
    expect(en.lang).toBe("en")
    expect(zh.lang).toBe("zh")
    expect(en.sections.map(s => s.page)).toEqual(zh.sections.map(s => s.page))
    for (const book of [zh, en]) {
      expect(book.pages).toHaveLength(19)
      expect(book.sections.length).toBeGreaterThan(100)
      const ids = book.pages.map(p => book.sections[p.start].page)
      expect(new Set(ids).size).toBe(19)
      expect(ids[6]).toBe("19-companion.md")
      expect(ids).toContain("02-models.md")
      for (const s of book.sections) {
        expect(s.source).not.toMatch(/dshgo:\/\/open|<!-- nav:/)
        for (const [, href] of s.source.matchAll(/\]\(([\w-]+\.md(?:#[^)]*)?)\)/g)) {
          expect(location(book, href), href).toBeGreaterThanOrEqual(0)
        }
      }
    }
    expect(zh.sections[location(zh, "04-phone-control.md")].chapter).toBe(harmony ? "系统操作" : "手机操控")
    expect(en.sections[location(en, "04-phone-control.md")].chapter).toBe(
      harmony ? "System actions" : "Phone control",
    )
  },
)

it("searches titles and body text locally, with the matching excerpt and no language leak", () => {
  const book = readGuide("ru", false)
  expect(search(book, "  TiMeLiNe ")[0].title).toContain("Timeline")
  expect(search(book, "MISSING_CREDENTIAL")[0].title).toContain("Troubleshooting")
  expect(search(book, "headless").some(x => /headless/i.test(x.summary))).toBe(true)
  expect(search(book, "子代理谱系")).toHaveLength(0)
  expect(search(book, "")).toHaveLength(19)
})

it("browses offline, follows section links without leaving the reader and changes language in place", async () => {
  await mount(false)
  expect(root.querySelectorAll(".guide-card")).toHaveLength(19)
  q<HTMLButtonElement>(".guide-card").click()
  expect(keys("上一节").disabled).toBe(true)
  expect(keys("问 AI").disabled).toBe(true)
  keys("下一节").click()
  expect(q(".guide-copy h2").textContent).toBe("开始新对话")
  topic("选择模型")
  expect(root.querySelector("a,img,iframe")).toBeNull()
  keys("模型与渠道").click()
  expect(q(".guide-copy h2").textContent).toBe("模型与渠道")
  choose(q<HTMLSelectElement>(".guide select"), "en")
  expect(q(".guide-copy h2").textContent).toBe("Models and providers")
  expect(q(".guide-copy").lang).toBe("en")
  expect(usePrompt).not.toHaveBeenCalled()
})

it("waits for composition to finish, restores search on return and treats queries as text", async () => {
  await mount()
  const input = q<HTMLInputElement>("input[type=search]")
  input.value = "时间线"
  input.dispatchEvent(new InputEvent("input", { isComposing: true }))
  expect(root.querySelectorAll(".guide-card")).toHaveLength(19)
  input.dispatchEvent(new Event("compositionend"))
  expect(q(".guide-card mark").textContent).toBe("时间线")
  q<HTMLButtonElement>(".guide-card").click()
  expect(q(".guide-copy h2").textContent).toContain("时间线")
  keys("指南目录").click()
  expect(input.value).toBe("时间线")
  input.value = "<img src=x>"
  input.dispatchEvent(new Event("input"))
  expect(q(".guide-index").textContent).toContain("没有匹配")
  expect(root.querySelector("img")).toBeNull()
  q<HTMLButtonElement>(".guide-search button").click()
  expect(input.value).toBe("")
  expect(root.querySelectorAll(".guide-card")).toHaveLength(19)
})

it("hands off one explicitly reviewed question and only the selected section to the draft hook", async () => {
  await mount()
  q<HTMLButtonElement>(".guide-card").click()
  topic("权限")
  keys("问 AI").click()
  expect(q("dialog").textContent).toContain("现有内容会保留")
  expect(q<HTMLTextAreaElement>("dialog textarea").value).toContain("完全权限")
  expect(q("dialog pre").textContent).toContain("新对话默认")
  keys("取消").click()
  expect(usePrompt).not.toHaveBeenCalled()
  keys("问 AI").click()
  const input = q<HTMLTextAreaElement>("dialog textarea")
  input.value = "  "
  input.dispatchEvent(new Event("input"))
  expect(keys("加入草稿").disabled).toBe(true)
  input.value = "  /plan 怎么取消？"
  input.dispatchEvent(new Event("input"))
  const add = keys("加入草稿")
  add.click()
  add.click()
  expect(usePrompt).toHaveBeenCalledOnce()
  const [text] = usePrompt.mock.calls[0]
  expect(text).toMatch(/^请根据下面的 DSH Go 指南/)
  expect(text).toContain("/plan 怎么取消？")
  expect(text).toContain("设置 › 权限")
  expect(text).toContain("新对话默认")
  expect(text).not.toMatch(/<!-- nav:|dshgo:\/\/open|选择章节|搜索设置/)
})

it("does not re-open a closed page after lazy loading or apply a dismissed host's question", async () => {
  dispose = guide.mount(root, { connected: true, usePrompt } as unknown as ToolContext)
  dispose?.()
  await vi.dynamicImportSettled()
  expect(root.querySelector(".guide-index")).toBeNull()
  await mount()
  q<HTMLButtonElement>(".guide-card").click()
  const ask = keys("问 AI")
  ask.click()
  const add = keys("加入草稿")
  dispose?.()
  add.click()
  expect(document.querySelector("dialog")).toBeNull()
  expect(usePrompt).not.toHaveBeenCalled()
})
