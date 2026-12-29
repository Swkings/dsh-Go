// @vitest-environment jsdom
import { afterEach, it, expect, vi } from "vitest"
import type { SubagentModels } from "../../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import type { ToolContext } from "../shell"
import { applyLanguage, languages, tr } from "../i18n"
import { runtimeSettings } from "./runtimeSettings"

const service = vi.hoisted(() => ({
  ReadRuntimeSettings: vi.fn(),
  ReadSubagentModels: vi.fn(),
  EditSubagentModels: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
const a = { provider: "p", model: "same" }
const b = { provider: "q", model: "same" }
const catalog = [
  { providerName: "First", modelName: "Alpha", route: a },
  { providerName: "Second", modelName: "Beta", route: b },
]
const state = (over: Partial<SubagentModels> = {}): SubagentModels => ({
  available: true,
  enabled: false,
  revision: 5,
  writable: true,
  allowedModels: null,
  catalog: null,
  catalogUnavailable: false,
  ...over,
})
const controls = () => Array.from(document.querySelectorAll<HTMLInputElement>(".subagent-options input"))
const labels = () => Array.from(document.querySelectorAll(".subagent-options label"), label => label.textContent)
const status = () => document.querySelector(".subagent-options + [role=status]")?.textContent
const click = (text: string) =>
  Array.from(document.querySelectorAll("button"))
    .find(b => b.textContent === text && !b.hidden)!
    .click()
const settle = () => new Promise<void>(resolve => setTimeout(resolve, 0))
const open = vi.fn()
let dispose: void | (() => void)
async function mount(initial: SubagentModels, connection = "original") {
  const root = document.createElement("div")
  document.body.append(root)
  service.ReadRuntimeSettings.mockResolvedValue({ connection, fields: [] })
  service.ReadSubagentModels.mockResolvedValueOnce(initial)
  dispose = runtimeSettings.mount(root, { host: "Test", open } as unknown as ToolContext)
  await settle()
  return root
}
afterEach(async () => {
  dispose?.()
  document.body.replaceChildren()
  vi.resetAllMocks()
  await applyLanguage("zh")
})

it("defers enabling until the first selection, verifies each fresh revision and refuses the final removal", async () => {
  const root = await mount(state())
  expect(controls()).toHaveLength(1)
  expect(service.ReadSubagentModels).toHaveBeenCalledExactlyOnceWith("original", false)
  service.ReadSubagentModels.mockResolvedValueOnce(state({ catalog }))
  controls()[0].click()
  await settle()
  expect(controls()[0].checked).toBe(true)
  expect(service.ReadSubagentModels).toHaveBeenLastCalledWith("original", true)
  expect(root.textContent).toContain("选一个模型后生效")
  expect(labels()).toEqual(["允许 AI 给子代理选模型", "Alphasame", "Betasame"])
  expect(service.EditSubagentModels).not.toHaveBeenCalled()
  const first = state({ enabled: true, catalog, allowedModels: [a], revision: 6 })
  service.EditSubagentModels.mockResolvedValueOnce(first)
  controls()[1].click()
  controls()[2].click()
  await settle()
  expect(service.EditSubagentModels).toHaveBeenCalledExactlyOnceWith("original", 5, "add", "p", "same")
  expect(controls().map(c => c.checked)).toEqual([true, true, false])
  service.EditSubagentModels.mockResolvedValueOnce({ ...first, revision: 7, allowedModels: [a, b] })
  controls()[2].click()
  await settle()
  expect(service.EditSubagentModels).toHaveBeenLastCalledWith("original", 6, "add", "q", "same")
  service.EditSubagentModels.mockResolvedValueOnce({ ...first, revision: 8 })
  controls()[2].click()
  await settle()
  expect(service.EditSubagentModels).toHaveBeenLastCalledWith("original", 7, "remove", "q", "same")
  controls()[1].click()
  expect(controls()[1].checked).toBe(true)
  expect(status()).toBe("至少保留一个模型")
  expect(service.EditSubagentModels).toHaveBeenCalledTimes(3)
  service.EditSubagentModels.mockResolvedValueOnce(state({ allowedModels: [a], revision: 9 }))
  controls()[0].click()
  await settle()
  expect(service.EditSubagentModels).toHaveBeenLastCalledWith("original", 8, "disable", "", "")
  expect(controls()).toHaveLength(1)
  expect(root.textContent).not.toContain("Alpha")
  service.EditSubagentModels.mockResolvedValueOnce({ ...first, revision: 10 })
  controls()[0].click()
  await settle()
  expect(service.EditSubagentModels).toHaveBeenLastCalledWith("original", 9, "enable", "", "")
  expect(controls()[1].checked).toBe(true)
  expect(status()).toBe("写入后已核对")
})

it("allows an empty pending selection to be cancelled locally or opened in model settings", async () => {
  const root = await mount(state())
  service.ReadSubagentModels.mockResolvedValueOnce(state())
  controls()[0].click()
  await settle()
  expect(root.textContent).toContain("还没有可选的模型")
  click("接入模型")
  expect(open).toHaveBeenCalledWith("models")
  controls()[0].click()
  expect(controls()[0].checked).toBe(false)
  expect(service.EditSubagentModels).not.toHaveBeenCalled()
})

it("keeps missing routes removable and distinguishes failed catalog reads from a missing route", async () => {
  const first = state({ enabled: true, allowedModels: [a, b], catalogUnavailable: true })
  const root = await mount(first)
  expect(root.textContent).toContain("没能读取模型")
  expect(root.textContent).toContain("已选模型")
  expect(root.textContent).not.toContain("已保存但当前不可用")
  service.ReadSubagentModels.mockResolvedValueOnce({ ...first, catalog: [catalog[0]], catalogUnavailable: false })
  click("重新读取")
  await settle()
  expect(root.textContent).toContain("已保存但当前不可用")
  expect(labels()).toEqual(["允许 AI 给子代理选模型", "Alphasame", "sameq"])
  service.EditSubagentModels.mockResolvedValueOnce(
    state({ enabled: true, allowedModels: [a], catalog: [catalog[0]], revision: 6 }),
  )
  controls()[2].click()
  await settle()
  expect(service.EditSubagentModels).toHaveBeenCalledExactlyOnceWith("original", 5, "remove", "q", "same")
  expect(root.textContent).not.toContain("已保存但当前不可用")
})

it("expires a pending switch when another user changes the revision", async () => {
  const root = await mount(state())
  service.ReadSubagentModels.mockResolvedValueOnce(state({ revision: 6, catalog, allowedModels: [a] }))
  controls()[0].click()
  await settle()
  expect(controls()[0].checked).toBe(false)
  expect(root.textContent).not.toContain("选一个模型后生效")
  expect(status()).toMatch(/已变更/)
  expect(service.EditSubagentModels).not.toHaveBeenCalled()
})

it.each([
  "settings/conflict",
  "settings/unknown",
  "settings/rejected",
  "settings/unverified",
  "dsh/disconnected",
  "untrusted diagnostic",
])("requires an explicit re-read on %s and never retries a write", async code => {
  const root = await mount(state({ enabled: true, catalog, allowedModels: [a] }))
  service.EditSubagentModels.mockRejectedValueOnce(new Error(code))
  controls()[2].click()
  await settle()
  expect(status()).not.toBe("")
  expect(root.textContent).not.toContain("untrusted diagnostic")
  expect(controls()[2].checked).toBe(false)
  controls()[2].click()
  expect(service.EditSubagentModels).toHaveBeenCalledTimes(1)
  service.ReadSubagentModels.mockResolvedValueOnce(
    state({ revision: 7, enabled: true, catalog, allowedModels: [a, b] }),
  )
  click("重新读取")
  await settle()
  expect(controls()[2].checked).toBe(true)
  expect(service.ReadSubagentModels).toHaveBeenLastCalledWith("original", false)
  expect(service.EditSubagentModels).toHaveBeenCalledTimes(1)
})

it("discards late receipts on disconnect and binds new edits only to the replacement host", async () => {
  let finish!: (value: SubagentModels) => void
  await mount(state({ enabled: true, catalog, allowedModels: [a] }))
  service.EditSubagentModels.mockImplementationOnce(
    () =>
      new Promise<SubagentModels>(resolve => {
        finish = resolve
      }),
  )
  const old = controls()[2]
  old.click()
  dispose?.()
  document.body.replaceChildren()
  await mount(state({ allowedModels: [a] }), "next")
  finish(state({ revision: 6, enabled: true, catalog, allowedModels: [a, b] }))
  await settle()
  old.click()
  expect(controls()).toHaveLength(1)
  expect(service.EditSubagentModels).toHaveBeenCalledTimes(1)
  service.EditSubagentModels.mockResolvedValueOnce(
    state({ revision: 6, enabled: true, catalog, allowedModels: [a] }),
  )
  controls()[0].click()
  await settle()
  expect(service.EditSubagentModels).toHaveBeenLastCalledWith("next", 5, "enable", "", "")
})

it("hides absent namespaces and respects read-only permissions and translations in all languages", async () => {
  const root = await mount(state({ available: false }))
  expect(root.textContent).not.toContain("子代理模型")
  expect(root.textContent).toContain("此主机没有可显示的运行参数。")
  for (const language of Object.keys(languages)) {
    dispose?.()
    document.body.replaceChildren()
    await applyLanguage(language)
    const page = await mount(
      state({ enabled: true, allowedModels: [a, b], catalog: [catalog[0]], writable: false }),
    )
    expect(page.textContent).toContain(tr("允许 AI 给子代理选模型"))
    expect(page.textContent).toContain(tr("只读"))
    expect(page.textContent).toContain(tr("已保存但当前不可用"))
    controls()[0].click()
    controls()[1].click()
  }
  expect(service.EditSubagentModels).not.toHaveBeenCalled()
})
