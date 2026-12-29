// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage, tr } from "../i18n"
import { mountAgentPresets } from "./agentPresets"

const api = vi.hoisted(() => ({
  promptConnection: vi.fn(),
  createWithPreset: vi.fn(),
  sendWithFiles: vi.fn(),
}))
const service = vi.hoisted(() => ({
  ReadAgentPresets: vi.fn(),
  ReadPresetTemplate: vi.fn(),
  BuildPresetFiles: vi.fn(),
}))
vi.mock("../api", () => ({ api }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)

const ctx = { openSession: vi.fn(), selectedWorkspace: vi.fn() }
const files = {
  packageJSON: '{"name":"@local/dsh-preset-reviews"}',
  patch: "- insert:\n    - id: preset-reviews\n      config: !!js '<i>literal</i>'\n",
  replacing: "",
}
const template = {
  source: "ref",
  prompt: "Initial",
  hasPersona: true,
  complete: false,
  rows: [
    { id: "planning", module: "cordis:group", kind: "context", enabled: true },
    { id: "tool-bash", module: "@deepseek-ai/dsh-tool-bash", kind: "tool", enabled: true },
    { id: "more", module: "skills", kind: "skill", enabled: false },
  ],
}
const catalog = {
  writable: false,
  presets: ["standard", "cordis", "review", "review-copy", "internal", "broken"].map(id => ({
    id,
    name: id.toUpperCase(),
    description: "test",
    editable: id === "review",
    internal: id === "internal",
    broken: id === "broken",
  })),
}
const wait = () => new Promise(resolve => setTimeout(resolve, 0))
const input = (selector: string) => document.querySelector<HTMLInputElement>(selector)!
const click = async (selector: string) => {
  input(selector).click()
  await wait()
}
const fill = (selector: string, value: string) => {
  const field = input(selector)
  field.value = value
  field.dispatchEvent(new Event("input", { bubbles: true }))
}
let unmount: () => void
async function mount() {
  const root = document.createElement("div")
  document.body.append(root)
  unmount = mountAgentPresets(root, "Dock", ctx)
  await wait()
}
async function preview() {
  await mount()
  await click(".agent-preset-new")
  fill(".preset-name", "Reviews")
  await click(".preset-preview")
}
beforeEach(async () => {
  await applyLanguage("zh")
  vi.resetAllMocks()
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  service.ReadAgentPresets.mockResolvedValue(catalog)
  service.ReadPresetTemplate.mockResolvedValue(template)
  service.BuildPresetFiles.mockResolvedValue(files)
  ctx.selectedWorkspace.mockReturnValue({ id: "space", label: "sandbox" })
  api.promptConnection.mockResolvedValue("owner")
  api.createWithPreset.mockResolvedValue("session")
  api.sendWithFiles.mockResolvedValue(undefined)
})
afterEach(() => {
  unmount?.()
  document.body.replaceChildren()
})

it("previews an explicit creator conversation and sends exactly once in the selected workspace", async () => {
  await mount()
  expect(document.querySelectorAll(".agent-preset-edit")).toHaveLength(1)
  expect(input('[data-preset="internal"] .agent-preset-copy')).toBeNull()
  expect(input('[data-preset="broken"] .agent-preset-copy')).toBeNull()
  await click(".agent-preset-new")
  expect(service.ReadPresetTemplate).toHaveBeenCalledWith("owner", "standard", false)
  fill(".preset-name", "Reviews!")
  expect(input(".preset-id").value).toBe("reviews")
  fill(".preset-prompt", "Review code")
  input(".preset-option input").click()
  input(".preset-author legend+label input").click()
  expect(input(".preset-author legend").textContent).toContain("0/1")
  await click(".preset-preview")
  expect(service.BuildPresetFiles).toHaveBeenCalledWith(
    "owner",
    expect.objectContaining({
      id: "reviews",
      source: "ref",
      baseId: "standard",
      prompt: "Review code",
      complete: true,
      enabled: [true, false, false],
    }),
    "",
  )
  expect(input(".preset-review").textContent).toContain("sandbox")
  expect(input(".preset-author strong").textContent).toBe("Dock")
  expect(input(".preset-review i")).toBeNull()
  const text = input(".preset-review pre").textContent
  expect(text).toContain("dsh-preset-reviews/package.json")
  expect(text).toContain(files.patch)
  expect(api.createWithPreset).not.toHaveBeenCalled()
  input(".preset-send").click()
  await click(".preset-send")
  expect(api.createWithPreset).toHaveBeenCalledExactlyOnceWith("owner", "", "space", "cordis")
  expect(service.BuildPresetFiles).toHaveBeenLastCalledWith("owner", expect.anything(), "session")
  expect(api.sendWithFiles).toHaveBeenCalledExactlyOnceWith("owner", "session", text, expect.any(String), [], [])
  expect(ctx.openSession).toHaveBeenCalledExactlyOnceWith("session")
})

it("copies to a free ID, validates user overrides and keeps form edits on return", async () => {
  await mount()
  await click('[data-preset="review"] .agent-preset-copy')
  expect(input(".preset-name").value).toBe("REVIEW 副本")
  expect(input(".preset-id").value).toBe("review-copy-2")
  expect(input(".preset-base").disabled).toBe(true)
  expect(service.ReadPresetTemplate).toHaveBeenCalledWith("owner", "review", false)
  fill(".preset-id", "cordis")
  fill(".preset-name", "My edited copy")
  await click(".preset-preview")
  expect(input(".preset-author [role=alert]").textContent).toBe(tr("这个标识已被使用"))
  expect(service.BuildPresetFiles).not.toHaveBeenCalled()
  fill(".preset-id", "custom")
  await click(".preset-preview")
  const old = input(".preset-send")
  await click(".preset-review button")
  expect(input(".preset-id").value).toBe("custom")
  expect(input(".preset-name").value).toBe("My edited copy")
  old.click()
  await wait()
  expect(api.createWithPreset).not.toHaveBeenCalled()
  await click(".preset-author header button")
  expect(input(".preset-review").textContent).toContain(tr("放弃未保存的修改？"))
  await click(".preset-review button")
  expect(input(".preset-id").value).toBe("custom")
})

it("locks the ID and identifies the entire bundle replacement before editing", async () => {
  service.BuildPresetFiles.mockResolvedValue({ ...files, replacing: "@local/editor" })
  await mount()
  await click(".agent-preset-edit")
  expect(input(".preset-id").readOnly).toBe(true)
  expect(input(".preset-id").value).toBe("review")
  expect(service.ReadPresetTemplate).toHaveBeenCalledWith("owner", "review", true)
  await click(".preset-preview")
  expect(input(".preset-review .problem").textContent).toContain("@local/editor")
  expect(input(".preset-review pre").textContent).toContain("先移除组合包 `@local/editor`")
  expect(api.createWithPreset).not.toHaveBeenCalled()
  service.BuildPresetFiles.mockResolvedValue({ ...files, replacing: "@local/different" })
  await click(".preset-send")
  expect(api.createWithPreset).not.toHaveBeenCalled()
  expect(document.body.textContent).not.toContain("@local/different")
})

it("blocks every action when the creator is broken and does not require setting override permission", async () => {
  service.ReadAgentPresets.mockResolvedValueOnce({
    presets: catalog.presets.map(p => ({ ...p, broken: p.id === "cordis" })),
  })
  await mount()
  expect(input(".agent-preset-new").hidden).toBe(true)
  expect(input(".agent-preset-copy")).toBeNull()
  expect(input(".agent-preset-edit")).toBeNull()
  await click(".agent-presets-refresh")
  expect(input(".agent-preset-new").hidden).toBe(false)
})

it("reloads the chosen base, suppresses private content and allows retry before preview", async () => {
  service.ReadPresetTemplate.mockRejectedValueOnce(new Error("private failure"))
  await mount()
  await click(".agent-preset-new")
  expect(input(".preset-preview").disabled).toBe(true)
  expect(document.body.textContent).not.toContain("private failure")
  input(".preset-base").value = "cordis"
  input(".preset-base").dispatchEvent(new Event("change"))
  await wait()
  expect(service.ReadPresetTemplate).toHaveBeenLastCalledWith("owner", "cordis", false)
  fill(".preset-name", "Start")
  service.BuildPresetFiles.mockResolvedValue({ ...files, patch: "password: fixture" })
  await click(".preset-preview")
  expect(document.body.textContent).not.toContain("fixture")
  expect(input(".preset-author [role=alert]").textContent).toContain("凭据")
  expect(input(".preset-send")).toBeNull()
})

it.each(["before", "after", "lost", "workspace", "closed", "navigate", "connection"])(
  "retires a %s confirmation",
  async phase => {
    await preview()
    if (phase === "workspace") ctx.selectedWorkspace.mockReturnValue({ id: "other", label: "other" })
    if (phase === "before") service.BuildPresetFiles.mockRejectedValue(new Error("dsh/disconnected"))
    if (phase === "after")
      service.BuildPresetFiles.mockResolvedValueOnce(files).mockRejectedValue(new Error("preset/stale"))
    if (phase === "connection") api.promptConnection.mockResolvedValue("replacement")
    if (phase === "lost") api.sendWithFiles.mockRejectedValue(new Error("private failure"))
    if (phase === "closed" || phase === "navigate")
      api.createWithPreset.mockImplementation(async () => {
        if (phase === "closed") input(".preset-author header button").click()
        else unmount()
        return "old"
      })
    await click(".preset-send")
    expect(api.createWithPreset).toHaveBeenCalledTimes(["before", "workspace"].includes(phase) ? 0 : 1)
    expect(api.sendWithFiles).toHaveBeenCalledTimes(["lost", "connection"].includes(phase) ? 1 : 0)
    expect(ctx.openSession).not.toHaveBeenCalled()
    if (phase === "lost") {
      expect(document.body.textContent).not.toContain("private failure")
      expect(document.body.textContent).toContain("避免重复提交")
      expect(input(".preset-send").disabled).toBe(true)
    }
  },
)
