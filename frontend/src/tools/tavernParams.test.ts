// @vitest-environment jsdom
import { afterEach, beforeAll, expect, test, vi } from "vitest"
import type { GenerationParams } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { modal } from "../ui"
import { editPrompts } from "./tavernPrompts"

const service = vi.hoisted(() => ({
  TavernPrompts: vi.fn(),
  TavernSetPrompts: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))

beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
afterEach(() => {
  document.body.replaceChildren()
  vi.resetAllMocks()
  vi.useRealTimers()
})

const persona = { id: "", name: "Mina", description: "", descriptionPosition: 0 }
const choice = { presetId: "", persona }
const apply = vi.fn()
const input = (key: keyof GenerationParams) =>
  document.querySelector<HTMLInputElement>('.tavern-params input[name="' + key + '"]')!
const output = (key: keyof GenerationParams) =>
  document.querySelector('output[data-effective="' + key + '"]')!.textContent
const save = async () => {
  document.querySelector<HTMLButtonElement>(".tavern-prompts .primary")!.click()
  await vi.advanceTimersByTimeAsync(0)
}

async function open(overrides?: GenerationParams | null, effective: GenerationParams = {}) {
  vi.useFakeTimers()
  service.TavernPrompts.mockResolvedValue({
    choice: { ...choice, overrides },
    effective,
    presets: [{ id: "P", name: "Book", preview: "" }],
  })
  const dialog = modal("预设与人设")
  await editPrompts(dialog, "card", "chat", apply)
  return dialog.querySelector<HTMLDetailsElement>(".tavern-params")!
}

test("distinguishes saved effective values from editable overrides when switching presets", async () => {
  const panel = await open(
    { temperature: 0, top_p: null, openai_max_tokens: 12, openai_max_context: 8192 },
    { temperature: 0, top_p: 1, openai_max_tokens: 2000, openai_max_context: 65536 },
  )
  expect(panel.open).toBe(false)
  panel.open = true
  expect(input("temperature").value).toBe("0")
  expect(output("temperature")).toBe("0")
  expect(input("top_p").value).toBe("")
  expect(output("top_p")).toBe("1")
  expect(input("openai_max_context").value).toBe("8192")
  expect(output("openai_max_context")).toBe("65536")
  expect(input("openai_max_tokens").value).toBe("12")
  expect(output("openai_max_tokens")).toBe("2000")
  expect(output("frequency_penalty")).toBe("未设置")
  input("top_p").value = "0"
  input("openai_max_context").value = "  "
  const preset = document.querySelector<HTMLSelectElement>(".tavern-prompts select")!
  preset.value = "P"
  preset.dispatchEvent(new Event("change"))
  expect(output("top_p")).toBe("1")
  await save()
  expect(service.TavernSetPrompts).toHaveBeenCalledExactlyOnceWith("card", "chat", {
    presetId: "P",
    persona,
    overrides: { temperature: 0, top_p: 0, openai_max_tokens: 12 },
  })
  expect(apply).toHaveBeenCalledOnce()
})

test.each([null, { openai_max_context: 0, openai_max_tokens: -2 }])(
  "omits untouched overrides for plain chats and legacy nonpositive lengths (%j)",
  async overrides => {
    await open(overrides)
    await save()
    expect(service.TavernSetPrompts).toHaveBeenCalledExactlyOnceWith("card", "chat", choice)
  },
)

test("reset is local until save and sends an explicit empty object", async () => {
  const panel = await open({ temperature: 0, top_p: 0.75, openai_max_context: 2048 })
  panel.open = true
  panel.querySelector<HTMLButtonElement>(".tavern-params-reset")!.click()
  expect([...panel.querySelectorAll("input")].every(e => e.value === "")).toBe(true)
  expect(service.TavernSetPrompts).not.toHaveBeenCalled()
  await save()
  expect(service.TavernSetPrompts).toHaveBeenCalledExactlyOnceWith("card", "chat", { ...choice, overrides: {} })
})

test.each([
  ["temperature", "NaN"],
  ["top_p", "1e999"],
  ["presence_penalty", "-"],
  ["frequency_penalty", "Infinity"],
  ["openai_max_tokens", "0"],
  ["openai_max_context", "-1"],
  ["openai_max_tokens", "2.5"],
] as const)("stops invalid %s input %s without clearing other fields", async (key, value) => {
  const panel = await open()
  const entry = input(key)
  entry.value = value
  await save()
  expect(panel.open).toBe(true)
  expect(entry.getAttribute("aria-invalid")).toBe("true")
  expect(document.activeElement).toBe(entry)
  expect(entry.value).toBe(value)
  expect(service.TavernSetPrompts).not.toHaveBeenCalled()
  expect(apply).not.toHaveBeenCalled()
})

test("preserves all six values across a host error and imposes no provider-specific bounds", async () => {
  const panel = await open()
  panel.open = true
  service.TavernSetPrompts.mockRejectedValueOnce(Error("tavern/invalid-parameters")).mockResolvedValueOnce({})
  const overrides = {
    temperature: 2.5,
    top_p: 0,
    presence_penalty: -3,
    frequency_penalty: 0,
    openai_max_context: 4194304,
    openai_max_tokens: 1,
  }
  for (const key of Object.keys(overrides) as (keyof GenerationParams)[]) input(key).value = String(overrides[key])
  await save()
  expect(apply).not.toHaveBeenCalled()
  expect(document.querySelector("dialog .problem")!.textContent).toContain("生成参数无效")
  expect(input("presence_penalty").value).toBe("-3")
  await save()
  expect(service.TavernSetPrompts).toHaveBeenLastCalledWith("card", "chat", { ...choice, overrides })
  expect(apply).toHaveBeenCalledOnce()
})
