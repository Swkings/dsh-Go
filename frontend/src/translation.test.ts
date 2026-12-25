// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { ThinkingBlock } from "./translation"
import { fragments, needsTranslation } from "./translationText"

const api = vi.hoisted(() => ({ TranslationLimits: vi.fn(), TranslateReasoning: vi.fn() }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => api)
const limits = { provider: "bing", targetLanguage: "auto", maxTextChars: 4000 }
beforeEach(() => {
  vi.resetAllMocks()
  api.TranslationLimits.mockResolvedValue(limits)
  api.TranslateReasoning.mockImplementation(async (_id, _scope, _provider, _lang, text) => "【" + text + "】")
})
afterEach(() => document.body.replaceChildren())
function display(text: string, live = false) {
  const block = new ThinkingBlock("id", "scope")
  document.body.append(block.update(text, live))
  return block
}
function press(block: ThinkingBlock, label: string) {
  const action = block.root.querySelector("button")!
  expect(action?.textContent).toBe(label)
  action.click()
}

it("matches the Dart UTF-16 fragment rules without losing paragraph separators or splitting an emoji", () => {
  const text = "First paragraph.\n\nSecond one is a bit longer than ten.\n \nTail still gro"
  const parts = fragments(text, true, 16)
  expect(parts.map(f => f.text + f.suffix).join("")).toBe(text)
  expect(parts[0]).toEqual({ text: "First paragraph.", suffix: "\n\n", complete: true })
  expect(parts.filter(f => !f.complete).map(f => f.text)).toEqual(["Tail still gro"])
  expect(fragments(text, false, 4000)[1].suffix).toBe("\n \n")
  expect(fragments("a🚢b", false, 2).map(f => f.text)).toEqual(["a", "🚢", "b"])
  expect(fragments("🚢a", false, 1).map(f => f.text)).toEqual(["🚢", "a"])
})

it("offers translation for foreign prose and skips native text, display math and code", () => {
  const chinese = "先梳理设置的保存流程，再确认每个步骤使用的语言和配置是否正确。"
  expect(needsTranslation("First sentence.\n\n" + chinese, "zh-CN")).toBe(true)
  for (const suffix of ["~~~\ngit status\n~~~", "$$arg max$$", "x y z", "\\[arg max\\]", "\x60git status\x60"]) {
    expect(needsTranslation(chinese + "\n" + suffix, "zh"), suffix).toBe(false)
  }
  for (const [lang, native] of [
    ["ru", "Сначала проверю настройки."],
    ["ja", "まず設定を確認します。"],
    ["ko", "먼저 설정을 확인하겠습니다."],
  ]) {
    expect(needsTranslation(native, lang)).toBe(false)
    expect(needsTranslation(native, "zh")).toBe(true)
    expect(needsTranslation(chinese, lang)).toBe(true)
  }
  expect(needsTranslation("The button says 登录 here.", "en")).toBe(false)
  expect(needsTranslation("Sí, revisaré la configuración.", "zh")).toBe(true)
  expect(needsTranslation("𠀀𠀁𠀂 id", "zh")).toBe(false)
})

it("probes only when expanded, translates after clicking, finishes the stream and reuses translated paragraphs", async () => {
  const block = display("One.\n\nTwo.\n\nThr", true)
  expect(api.TranslationLimits).not.toHaveBeenCalled()
  block.root.open = true
  await vi.waitFor(() => expect(block.root.textContent).toContain("bing · zh"))
  expect(api.TranslateReasoning).not.toHaveBeenCalled()
  press(block, "翻译")
  const content = block.root.querySelector(".plain")!
  await vi.waitFor(() => expect(content.textContent).toBe("【One.】\n\n【Two.】\n\nThr"))
  expect(api.TranslateReasoning.mock.calls.map(c => c.at(-1))).toEqual(["One.", "Two."])
  block.update("One.\n\nTwo.\n\nThree.")
  await vi.waitFor(() => expect(content.textContent).toContain("【Three.】"))
  expect(api.TranslateReasoning).toHaveBeenLastCalledWith("id", "scope", "bing", "zh", "Three.")
  press(block, "查看原文")
  expect(content.textContent).toBe("One.\n\nTwo.\n\nThree.")
  press(block, "查看译文")
  expect(api.TranslateReasoning).toHaveBeenCalledTimes(3)
})

it("retries explicitly, protects both source and response and requires a fresh decision for a changed route", async () => {
  const block = display("Some text password=private")
  api.TranslateReasoning.mockRejectedValueOnce(new Error("private failure"))
  block.root.open = true
  await vi.waitFor(() => expect(block.root.textContent).toContain("bing · zh"))
  press(block, "翻译")
  await vi.waitFor(() => expect(block.root.textContent).toContain("翻译暂不可用"))
  expect(block.root.textContent).not.toContain("private")
  expect(api.TranslateReasoning.mock.calls[0][4]).toBe("Some text password=••••••")
  api.TranslationLimits.mockResolvedValue({ ...limits, provider: "google", targetLanguage: "ja" })
  press(block, "重试")
  await vi.waitFor(() => expect(block.root.textContent).toContain("google · ja"))
  expect(api.TranslateReasoning).toHaveBeenCalledTimes(1)
  api.TranslateReasoning.mockResolvedValueOnce("password=hidden")
  press(block, "翻译")
  await vi.waitFor(() => expect(block.root.querySelector(".plain")?.textContent).toBe("password=••••••"))
})

it("cancels pending work on collapse without delivering its stale reply or requesting more", async () => {
  const cancel = vi.fn()
  let resolve!: (v: string) => void
  const task = Object.assign(
    new Promise<string>(done => {
      resolve = done
    }),
    { cancel },
  )
  api.TranslateReasoning.mockReturnValueOnce(task)
  const block = display("One.\n\nTwo.")
  block.root.open = true
  await vi.waitFor(() => expect(block.root.textContent).toContain("bing · zh"))
  press(block, "翻译")
  block.root.open = false
  await vi.waitFor(() => expect(cancel).toHaveBeenCalledOnce())
  resolve("late")
  await task
  expect(api.TranslateReasoning).toHaveBeenCalledOnce()
  expect(block.root.textContent).not.toContain("late")
})
