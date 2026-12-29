// @vitest-environment jsdom
import { afterEach, beforeAll, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { runtimeSettings } from "./runtimeSettings"

const service = vi.hoisted(() => ({
  ReadRuntimeSettings: vi.fn(),
  EditRuntimeSetting: vi.fn(),
  ReadSubagentModels: vi.fn(async () => ({ available: false })),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))

const version = { namespace: "agent-loop", key: "maxParallelToolCalls", revision: 6 }
const initial = { ...version, value: 10, min: 1, step: 1, custom: false, writable: true }
const state = (...fields: unknown[]) => ({ connection: "a", fields })
const root = document.createElement("div")
const get = (text: string) => [...document.querySelectorAll("button")].find(b => b.textContent === text)!
const dialog = () => document.querySelector<HTMLDialogElement>("dialog[open]")!
const settle = () => new Promise<void>(resolve => setTimeout(resolve, 0))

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
  vi.resetAllMocks()
  root.replaceChildren()
  document.body.replaceChildren()
})
async function open(...fields: unknown[]) {
  document.body.append(root)
  service.ReadRuntimeSettings.mockResolvedValue(state(...fields))
  const dispose = runtimeSettings.mount(root, { host: "test host" } as ToolContext)
  await settle()
  return dispose
}

it("uses host limits, updates only the selected field, then resets with the confirmed revision", async () => {
  const dispose = await open(initial, { ...initial, key: "timeoutMs", namespace: "pwsh-sandbox", writable: false })
  expect(root.textContent).toContain("只读")
  expect(root.querySelectorAll('[aria-label^="编辑"]')).toHaveLength(1)
  get("编辑").click()
  const input = dialog().querySelector("input")!
  const save = get("保存修改")
  expect(get("恢复默认值").hidden).toBe(true)
  for (const invalid of ["", "0", "2.5", "10"]) {
    input.value = invalid
    input.dispatchEvent(new Event("input"))
    expect(save.disabled).toBe(true)
  }
  input.value = "4"
  input.dispatchEvent(new Event("input"))
  service.EditRuntimeSetting.mockResolvedValueOnce(state({ ...initial, value: 4, revision: 7, custom: true }))
  save.click()
  await settle()
  expect(service.EditRuntimeSetting).toHaveBeenCalledExactlyOnceWith("a", { ...version, reset: false, value: 4 })
  expect(root.querySelector(".runtime-value")?.textContent).toBe("4")
  get("编辑").click()
  const reset = get("恢复默认值")
  expect(reset.hidden).toBe(false)
  service.EditRuntimeSetting.mockResolvedValueOnce(state(initial))
  reset.click()
  await settle()
  expect(service.EditRuntimeSetting).toHaveBeenLastCalledWith("a", {
    ...version,
    revision: 7,
    reset: true,
    value: null,
  })
  expect(root.querySelector(".runtime-value")?.textContent).toBe("10")
  dispose?.()
})

it.each(["settings/conflict", "settings/unverified", "settings/unknown"])("does not replay on %s", async code => {
  const dispose = await open({ ...initial, key: "personaSuffix", namespace: "system-prompt", value: "hi" })
  get("编辑").click()
  const input = dialog().querySelector("textarea")!
  input.value = "one\ntwo"
  input.dispatchEvent(new Event("input"))
  service.EditRuntimeSetting.mockRejectedValue(new Error(code))
  get("保存修改").click()
  await settle()
  expect(input.value).toBe("one\ntwo")
  expect(dialog().querySelector("[role=alert]")!.textContent).toMatch(/核对|检查/)
  get("保存修改").click()
  expect(service.EditRuntimeSetting).toHaveBeenCalledTimes(1)
  dispose?.()
  expect(dialog()).toBeFalsy()
})

it("can disable a recommendation after a rejected write without string coercion", async () => {
  const dispose = await open({ ...initial, key: "enabled", namespace: "action-cards", value: true })
  get("编辑").click()
  const input = dialog().querySelector("input")!
  input.click()
  service.EditRuntimeSetting.mockRejectedValueOnce(new Error("settings/rejected"))
  get("保存修改").click()
  await settle()
  expect(input.disabled).toBe(false)
  expect(dialog().textContent).toContain("主机拒绝了更改")
  expect(service.EditRuntimeSetting).toHaveBeenCalledExactlyOnceWith(
    "a",
    expect.objectContaining({ value: false }),
  )
  dispose?.()
})

it("re-reads a competing edit in the same dialog without replaying the draft", async () => {
  const item = { ...initial, key: "personaPrefix", namespace: "system-prompt", value: "original" }
  const dispose = await open(item)
  get("编辑").click()
  const input = dialog().querySelector("textarea")!
  input.value = "my draft"
  input.dispatchEvent(new Event("input"))
  service.EditRuntimeSetting.mockRejectedValueOnce(new Error("settings/conflict"))
  get("保存修改").click()
  await settle()
  expect(input.disabled).toBe(false)
  expect(input.readOnly).toBe(true)
  service.ReadRuntimeSettings.mockResolvedValueOnce(state({ ...item, value: "from elsewhere", revision: 11 }))
  get("重新读取").click()
  await settle()
  expect(input.readOnly).toBe(false)
  expect(input.value).toBe("my draft")
  expect(dialog().textContent).toContain("from elsewhere")
  expect(service.EditRuntimeSetting).toHaveBeenCalledTimes(1)
  service.EditRuntimeSetting.mockResolvedValueOnce(state({ ...item, value: input.value, revision: 12 }))
  get("核对后保存").click()
  await settle()
  expect(service.EditRuntimeSetting).toHaveBeenLastCalledWith(
    "a",
    expect.objectContaining({ revision: 11, value: input.value }),
  )
  dispose?.()
})

it("reveals full read-only text but does not redisplay or save a masked prompt", async () => {
  const long = "example ".repeat(300) + "last word"
  const item = { ...initial, key: "personaPrefix", namespace: "system-prompt", value: long, writable: false }
  const marker = "example".repeat(4)
  const dispose = await open(item, { ...item, key: "personaSuffix", value: "password=" + marker, writable: true })
  expect(root.querySelector("details pre")!.textContent).toBe(long)
  expect(root.textContent).not.toContain(marker)
  get("编辑").click()
  const input = dialog().querySelector("textarea")!
  expect(input.value).toBe("")
  expect(get("保存修改").disabled).toBe(true)
  input.value = "password=" + marker
  input.dispatchEvent(new Event("input"))
  get("保存修改").click()
  expect(service.EditRuntimeSetting).not.toHaveBeenCalled()
  input.value = "new persona"
  input.dispatchEvent(new Event("input"))
  expect(get("保存修改").disabled).toBe(false)
  dispose?.()
})

it("rechecks masking if a reloaded host value is now sensitive", async () => {
  const item = { ...initial, key: "personaPrefix", namespace: "system-prompt", value: "ordinary" }
  const dispose = await open(item)
  get("编辑").click()
  const input = dialog().querySelector("textarea")!
  input.value = ""
  input.dispatchEvent(new Event("input"))
  service.EditRuntimeSetting.mockRejectedValueOnce(new Error("settings/conflict"))
  get("保存修改").click()
  await settle()
  service.ReadRuntimeSettings.mockResolvedValueOnce(
    state({ ...item, value: "password=" + "sample".repeat(4), revision: 22 }),
  )
  get("重新读取").click()
  await settle()
  expect(get("核对后保存").disabled).toBe(true)
  expect(dialog().textContent).not.toContain("sample".repeat(4))
  input.value = "my replacement"
  input.dispatchEvent(new Event("input"))
  expect(get("核对后保存").disabled).toBe(false)
  dispose?.()
})

it("accepts zero subagent depth, keeps the shared revision and rechecks changed limits after a conflict", async () => {
  const depth = { ...initial, namespace: "subagent", key: "maxDepth", value: 1, min: 0, max: 10 }
  const active = { ...depth, key: "maxActiveSubagents", value: 8, min: 1, max: 20 }
  const dispose = await open(depth, active)
  expect(root.querySelector("h3")?.textContent).toBe("子代理")
  get("编辑").click()
  const input = dialog().querySelector("input")!
  expect(input.min).toBe("0")
  input.value = "0"
  input.dispatchEvent(new Event("input"))
  service.EditRuntimeSetting.mockResolvedValueOnce(
    state({ ...depth, value: 0, custom: true, revision: 7 }, { ...active, revision: 7 }),
  )
  get("保存修改").click()
  await settle()
  expect(service.EditRuntimeSetting).toHaveBeenCalledExactlyOnceWith("a", {
    namespace: "subagent",
    key: "maxDepth",
    value: 0,
    revision: 6,
    reset: false,
  })
  root.querySelector<HTMLButtonElement>('[aria-label="编辑 · 同时运行上限"]')!.click()
  const limit = dialog().querySelector("input")!
  const save = get("保存修改")
  for (const value of ["0", "12.5", "21"]) {
    limit.value = value
    limit.dispatchEvent(new Event("input"))
    expect(save.disabled).toBe(true)
  }
  limit.value = "12"
  limit.dispatchEvent(new Event("input"))
  service.EditRuntimeSetting.mockRejectedValueOnce(new Error("settings/conflict"))
  save.click()
  await settle()
  expect(service.EditRuntimeSetting).toHaveBeenLastCalledWith("a", {
    namespace: "subagent",
    key: "maxActiveSubagents",
    value: 12,
    revision: 7,
    reset: false,
  })
  service.ReadRuntimeSettings.mockResolvedValueOnce(state({ ...active, value: 2, max: 6, revision: 8 }))
  get("重新读取").click()
  await settle()
  expect(limit.value).toBe("12")
  expect(limit.max).toBe("6")
  expect(save.disabled).toBe(true)
  dispose?.()
})
