// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage, tr } from "../i18n"
import { mountPermissions } from "./permissions"

const api = vi.hoisted(() => ({
  promptConnection: vi.fn(),
  readPermissionDefaults: vi.fn(),
  setPermissionDefault: vi.fn(),
  applyChatOption: vi.fn(),
}))
vi.mock("../api", () => ({ api }))

const limited = { name: "Limited", value: "read-only" }
const workspace = { name: "Workspace", value: "workspace-write" }
const full = { name: "Full", value: "danger-full-access" }
const auto = { name: "Auto", value: "auto" }
const defaults = {
  defaultPreset: workspace.value,
  defaultOptions: [limited, workspace, full],
  options: [limited, workspace, full, auto],
  revision: 7,
  writable: true,
  invalidDefault: false,
}
const broken = {
  ...defaults,
  defaultPreset: "",
  options: null,
  defaultOptions: null,
  invalidDefault: true,
}
const root = document.createElement("section")
const session = document.createElement("select")
const settle = () => new Promise<void>(resolve => setTimeout(resolve, 0))
const query = <T extends HTMLElement = HTMLButtonElement>(selector: string) => document.querySelector<T>(selector)!
const accept = () => query("dialog .tool-row button:last-child")
const checkbox = () => query<HTMLInputElement>("dialog input[type=checkbox]")
const refresh = () => query("section button").click()
let dispose: () => void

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
  vi.resetAllMocks()
  api.promptConnection.mockResolvedValue("7")
  session.replaceChildren(new Option("First", "chat"), new Option("Second", "other"))
  document.body.replaceChildren(root, session)
})
afterEach(async () => {
  dispose()
  await applyLanguage("zh")
})

async function mount(state: unknown = defaults, hasSession = true) {
  api.readPermissionDefaults.mockResolvedValue(state)
  dispose = mountPermissions(root, "Lab", () => (hasSession ? session : undefined))
  await settle()
}

function picker(current = false) {
  const title = current ? tr("选择权限预设") : tr("新会话默认权限")
  return query<HTMLSelectElement>(`select[aria-label="${title}"]`)
}

function choose(value: string, current = false) {
  const select = picker(current)
  select.value = value
  select.dispatchEvent(new Event("change"))
  select.parentElement!.querySelector("button")!.click()
}

it("keeps Auto session-only and binds the checked choice to the selected session", async () => {
  await mount()
  expect(Array.from(picker().options, o => o.value)).not.toContain("auto")
  choose("auto", true)
  expect(query("dialog").textContent).toContain("First")
  expect(query("dialog").textContent).toContain("误判")
  expect(accept().disabled).toBe(true)
  accept().click()
  expect(api.applyChatOption).not.toHaveBeenCalled()
  checkbox().click()
  accept().click()
  await settle()
  expect(api.applyChatOption).toHaveBeenCalledExactlyOnceWith("7", "chat", { permission: "auto" })
  expect(api.setPermissionDefault).not.toHaveBeenCalled()
  expect(root.textContent).toContain("已应用预设")
})

it("requires a fresh risk acknowledgement and explicit commit even without any open sessions", async () => {
  await applyLanguage("en")
  await mount(defaults, false)
  choose(full.value)
  expect(query("dialog").textContent).toContain("Lab")
  expect(query("dialog").textContent).toContain("Full access")
  expect(query("dialog").textContent).toContain("data loss")
  checkbox().click()
  query("dialog .tool-row button").click()
  expect(api.setPermissionDefault).not.toHaveBeenCalled()
  choose(full.value)
  expect(accept().disabled).toBe(true)
  checkbox().click()
  api.setPermissionDefault.mockResolvedValueOnce({ ...defaults, defaultPreset: full.value, revision: 8 })
  accept().click()
  await settle()
  expect(api.setPermissionDefault).toHaveBeenCalledExactlyOnceWith("7", 7, full.value, false)
  expect(root.textContent).toContain("Host default · Full access")
  expect(api.applyChatOption).not.toHaveBeenCalled()
  choose(limited.value)
  expect(checkbox()).toBeNull()
  api.setPermissionDefault.mockResolvedValueOnce({ ...defaults, defaultPreset: limited.value, revision: 9 })
  accept().click()
  await settle()
  expect(api.setPermissionDefault).toHaveBeenLastCalledWith("7", 8, limited.value, false)
  expect(root.textContent).toContain("Saved and verified")
})

it("offers only explicit recovery of invalid Auto without a session command", async () => {
  await mount(broken)
  expect(root.textContent).toContain("恢复默认值")
  expect(root.querySelector("select")).toBeNull()
  expect(api.setPermissionDefault).not.toHaveBeenCalled()
  query(".tool-list button").click()
  expect(api.setPermissionDefault).not.toHaveBeenCalled()
  checkbox().click()
  api.setPermissionDefault.mockResolvedValueOnce({ ...defaults, revision: 8 })
  accept().click()
  await settle()
  expect(api.setPermissionDefault).toHaveBeenCalledExactlyOnceWith("7", 7, "", true)
  expect(api.applyChatOption).not.toHaveBeenCalled()
  expect(root.textContent).not.toContain("恢复默认值")
  expect(picker(true).textContent).toContain("自动审查")
})

it.each([true, false])("never sends confirmation to a replacement host (session %s)", async current => {
  await mount()
  choose(full.value, current)
  checkbox().click()
  api.promptConnection.mockResolvedValue("8")
  accept().click()
  await settle()
  refresh()
  await settle()
  expect(api.setPermissionDefault).not.toHaveBeenCalled()
  expect(api.applyChatOption).not.toHaveBeenCalled()
  expect(api.readPermissionDefaults).toHaveBeenCalledExactlyOnceWith("7")
  expect(root.textContent).toContain("连接已更换")
})

it("prevents a late permission confirmation after leaving the page", async () => {
  await mount()
  choose(limited.value)
  const save = accept()
  dispose()
  save.click()
  await settle()
  expect(query("dialog")).toBeNull()
  expect(api.setPermissionDefault).not.toHaveBeenCalled()
})

it.each([false, true])("supports session changes without defaults (writable %s)", async writable => {
  await mount({ ...defaults, defaultOptions: [], writable })
  expect(root.textContent).toContain(writable ? "未提供可选" : "只读")
  expect(picker()).toBeNull()
  expect(picker(true)).not.toBeNull()
})

it.each(["settings/conflict", "settings/unknown", "wrong receipt"])("requires a refresh after %s", async code => {
  await mount()
  choose(limited.value)
  if (code === "wrong receipt") api.setPermissionDefault.mockResolvedValueOnce({ ...defaults, revision: 8 })
  else api.setPermissionDefault.mockRejectedValueOnce(new Error(code))
  accept().click()
  await settle()
  expect(picker()).toBeNull()
  expect(root.querySelector(".problem")!.textContent).toMatch(/刷新|未能核对/)
  api.readPermissionDefaults.mockResolvedValueOnce({ ...defaults, defaultPreset: limited.value, revision: 8 })
  refresh()
  await settle()
  expect(root.textContent).toContain("主机默认值 · 只读")
  expect(api.setPermissionDefault).toHaveBeenCalledOnce()
})
