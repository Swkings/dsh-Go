// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { profile } from "./profile"

const bridge = vi.hoisted(() => ({ PreviewProfile: vi.fn(), ApplyProfile: vi.fn() }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => bridge)
vi.mock("../api", () => ({ api: {} }))

const root = document.createElement("section")
const plan = {
  id: "plan",
  skipped: 1,
  changes: [
    { id: "theme", namespace: "ui-theme", path: ["preference"], current: "light", value: "dark" },
    { id: "limit", namespace: "ui-workspace", path: ["recentViewLimit"], current: 8, value: 16 },
  ],
}
let dispose: ReturnType<typeof profile.mount>
const find = <T extends HTMLElement>(selector: string) => root.querySelector<T>(selector)!
const preview = () => find<HTMLButtonElement>(".tool-row button")
const apply = () => find<HTMLButtonElement>(".profile-results button")
const type = (value: string) => {
  const code = find<HTMLTextAreaElement>("textarea")
  code.value = value
  code.dispatchEvent(new Event("input"))
}

beforeEach(() => {
  vi.resetAllMocks()
  bridge.PreviewProfile.mockResolvedValue(plan)
  document.body.append(root)
  dispose = profile.mount(root, { host: "test host" } as ToolContext)
})
afterEach(() => {
  dispose?.()
  root.replaceChildren()
  root.remove()
})

it("requires individual opt-in and sends only IDs even if the change label was edited", async () => {
  expect(preview().disabled).toBe(true)
  type("sample")
  preview().click()
  await vi.waitFor(() => expect(apply()).toBeTruthy())
  expect(root.textContent).toContain("test host")
  expect(root.textContent).toContain("已跳过 1")
  expect(root.textContent).toContain("light → dark")
  expect(apply().disabled).toBe(true)
  expect(bridge.ApplyProfile).not.toHaveBeenCalled()
  find(".profile-results label span").textContent = "light → something else"
  find(".profile-results input").click()
  bridge.ApplyProfile.mockResolvedValue([{ namespace: "ui-theme", status: "applied", count: 1 }])
  apply().click()
  expect(apply()).toBeNull()
  await vi.waitFor(() => expect(root.textContent).toContain("写入后已核对"))
  expect(bridge.ApplyProfile.mock.calls).toEqual([["plan", ["theme"]]])
})

it("discards the previous selection whenever the input changes", async () => {
  type("first")
  preview().click()
  await vi.waitFor(() => expect(apply()).toBeTruthy())
  find(".profile-results input").click()
  type("second")
  expect(apply()).toBeNull()
  bridge.PreviewProfile.mockResolvedValue({ changes: [] })
  preview().click()
  await vi.waitFor(() => expect(root.textContent).toContain("没有可导入的差异"))
  expect(bridge.ApplyProfile).not.toHaveBeenCalled()
})

it.each([
  ["unknown", "不要重复提交"],
  ["unverified", "未能核对"],
  ["conflict", "预览后数据发生了变化"],
])("does not report success or retry after %s", async (status, message) => {
  type("sample")
  preview().click()
  await vi.waitFor(() => expect(apply()).toBeTruthy())
  find(".profile-results input").click()
  bridge.ApplyProfile.mockResolvedValue([{ namespace: "ui-theme", status, count: 1 }])
  apply().click()
  await vi.waitFor(() => expect(root.textContent).toContain(message))
  expect(apply()).toBeNull()
  expect(root.textContent).not.toContain("写入后已核对")
  expect(bridge.ApplyProfile).toHaveBeenCalledTimes(1)
})

it("reads the file locally and ignores a late response after leaving the tool", async () => {
  let finish!: (value: typeof plan) => void
  const response = new Promise<typeof plan>(resolve => (finish = resolve))
  bridge.PreviewProfile.mockReturnValue(response)
  const file = find<HTMLInputElement>("input[type=file]")
  Object.defineProperty(file, "files", { value: [new File(["inline"], "p.dshgo")] })
  file.dispatchEvent(new Event("change"))
  preview().click()
  await vi.waitFor(() => expect(bridge.PreviewProfile).toHaveBeenCalledWith("inline"))
  dispose?.()
  finish(plan)
  await response
  expect(apply()).toBeNull()
})
