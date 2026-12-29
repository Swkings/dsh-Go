// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage, languages, tr } from "../i18n"
import { showDirector } from "./tavernDirector"

const service = vi.hoisted(() => ({
  TavernDirector: vi.fn(),
  TavernRunDirector: vi.fn(),
  TavernSetDirector: vi.fn(),
  TavernSetDirectorMemory: vi.fn(),
  TavernSetDirectorPackPrompts: vi.fn(),
  TavernSetDirectorPackStateEvents: vi.fn(),
  TavernLegacyEventPrompts: vi.fn(),
  TavernAdoptLegacyEventPrompts: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))

const ready = {
  enabled: false,
  every: 3,
  running: false,
  updatedAt: 1,
  stale: false,
  memoryCount: 2,
  memoryEnabled: false,
  packPromptsAvailable: true,
  packPromptsEnabled: false,
  packPromptsRegistry: "private-registry-A",
}
const active = { ...ready, enabled: true, packPromptsEnabled: true, memoryEnabled: true }
const read = service.TavernDirector
const grant = service.TavernSetDirectorPackPrompts
const tick = () => vi.advanceTimersByTimeAsync(0)
let dialog: HTMLDialogElement
const q = <T extends HTMLElement = HTMLInputElement>(selector: string) => dialog.querySelector<T>(selector)!
const toggle = () => q(".tavern-pack-prompts-toggle")
const agree = () => q<HTMLButtonElement>(".tavern-pack-prompts-confirm")
const memory = () => q(".tavern-memory-toggle")
const auto = () => q(`[aria-label="${tr("自动导演")}"]`)

async function open() {
  dialog = document.createElement("dialog")
  document.body.replaceChildren(dialog)
  showDirector(
    dialog,
    "host",
    "room",
    { endpoint: "https://example.invalid", model: "helper", key: "" },
    document.createElement("textarea"),
    vi.fn(async () => {}),
  )
  await tick()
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
  vi.useFakeTimers()
  read.mockResolvedValue(ready)
})
afterEach(() => {
  dialog.close()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

const legacy = {
  ...active,
  packStateEventsAvailable: true,
  packStateEventsEnabled: true,
  packStateEventsRegistry: "state",
  legacyEventPrompts: 2,
}
const preview = service.TavernLegacyEventPrompts
const adopt = service.TavernAdoptLegacyEventPrompts
const openLegacy = () => q<HTMLButtonElement>(".tavern-legacy-events > button")
const confirmLegacy = () => q<HTMLButtonElement>(".tavern-legacy-events .primary")
const oldQueue = { revision: "private-revision", prompts: ["<b>hello</b>", "second\nline"] }

it.each(["enabled", "packStateEventsEnabled", "packPromptsEnabled"])(
  "shows only the legacy count when %s is off",
  async key => {
    read.mockResolvedValue({ ...legacy, [key]: false })
    await open()
    expect(q(".tavern-legacy-events").textContent).toContain("2 条")
    expect(openLegacy()).toBeNull()
    expect(preview).not.toHaveBeenCalled()
    expect(adopt).not.toHaveBeenCalled()
  },
)

it("shows literal prompts only on demand and confirms exactly the reviewed revision", async () => {
  read.mockResolvedValue(legacy)
  preview.mockResolvedValueOnce(oldQueue).mockResolvedValueOnce({ ...oldQueue, revision: "new" })
  adopt.mockResolvedValue({ ...legacy, legacyEventPrompts: 0 })
  await open()
  expect(preview).not.toHaveBeenCalled()
  openLegacy().click()
  await tick()
  expect(preview).toHaveBeenCalledWith("host", "room")
  const list = q(".tavern-legacy-prompts")
  expect(list.querySelector("b")).toBeNull()
  expect([...list.children].map(node => node.textContent)).toEqual(oldQueue.prompts)
  expect(dialog.textContent).not.toContain(oldQueue.revision)
  const old = confirmLegacy()
  q(".tavern-legacy-events .tool-row button").click()
  old.click()
  expect(adopt).not.toHaveBeenCalled()
  expect(dialog.textContent).not.toContain("hello")
  openLegacy().click()
  await tick()
  confirmLegacy().click()
  confirmLegacy().click()
  await tick()
  expect(adopt).toHaveBeenCalledExactlyOnceWith("host", "room", "new")
  expect(q(".tavern-legacy-events").hidden).toBe(true)
  expect(dialog.textContent).not.toContain("hello")
  expect(service.TavernRunDirector).not.toHaveBeenCalled()
})

it("discards delayed previews and never puts a raw storage error in the director", async () => {
  read.mockResolvedValue(legacy)
  let resolve!: (value: typeof oldQueue) => void
  preview
    .mockRejectedValueOnce(new Error("/private/archive"))
    .mockReturnValueOnce(new Promise(done => (resolve = done)))
  await open()
  openLegacy().click()
  await tick()
  expect(q(".tavern-legacy-events [role=alert]").textContent).not.toContain("/private")
  openLegacy().click()
  dialog.close()
  resolve(oldQueue)
  await tick()
  expect(dialog.textContent).not.toContain("hello")
  expect(confirmLegacy()).toBeNull()
})

it("discards a stale grant and refreshes the queue without replaying the confirmation", async () => {
  read.mockResolvedValueOnce(legacy).mockResolvedValueOnce(ready)
  preview.mockResolvedValueOnce(oldQueue)
  adopt.mockRejectedValueOnce(new Error("tavern/director-pack-prompts-stale"))
  await open()
  openLegacy().click()
  await tick()
  confirmLegacy().click()
  await tick()
  expect(read).toHaveBeenCalledTimes(2)
  expect(adopt).toHaveBeenCalledTimes(1)
  expect(q(".tavern-legacy-events").hidden).toBe(true)
  expect(dialog.textContent).not.toContain("hello")
})

it("requires explicit consent for the current registry only and retires previous suggestions", async () => {
  const plan = {
    ...ready,
    output: { beat: "old beat", notes: "", suggestions: [{ text: "old choice", risk: "" }] },
  }
  read.mockResolvedValue(plan)
  grant.mockResolvedValue({ ...plan, stale: true, packPromptsEnabled: true })
  await open()
  expect(q(".tavern-suggestion")).not.toBeNull()
  expect(toggle().checked).toBe(false)
  toggle().click()
  expect(toggle().checked).toBe(false)
  expect(memory().disabled).toBe(true)
  const old = agree()
  for (const warning of [
    "当前对话",
    "更换版本",
    "主模型",
    "自动导演",
    "完整回复后",
    "即使尚未发送",
    "JSONL",
    "不会补发",
  ])
    expect(q(".tavern-pack-prompts").textContent).toContain(warning)
  expect(dialog.outerHTML).not.toContain(ready.packPromptsRegistry)
  q(".tavern-pack-prompts button").click()
  expect(document.activeElement).toBe(toggle())
  toggle().click()
  old.click()
  expect(grant).not.toHaveBeenCalled()
  agree().click()
  agree().click()
  await tick()
  expect(grant).toHaveBeenCalledExactlyOnceWith("host", "room", true, ready.packPromptsRegistry)
  expect(toggle().checked).toBe(true)
  expect(auto().checked).toBe(false)
  expect(memory().checked).toBe(false)
  expect(q(".tavern-suggestion")).toBeNull()
  expect(q(".tavern-beat").textContent).toBe("old beat")
  expect(service.TavernSetDirector).not.toHaveBeenCalled()
  expect(service.TavernRunDirector).not.toHaveBeenCalled()
  expect(service.TavernSetDirectorMemory).not.toHaveBeenCalled()
})

it("refreshes a rejected registry without granting the replacement, and ignores detached confirmations", async () => {
  const next = { ...ready, packPromptsRegistry: "private-registry-B", memoryEnabled: true }
  read.mockResolvedValueOnce(ready).mockResolvedValue(next)
  grant
    .mockRejectedValueOnce(new Error("tavern/director-pack-prompts-stale"))
    .mockResolvedValue({ ...next, packPromptsEnabled: true })
  await open()
  toggle().click()
  const first = agree()
  first.click()
  await tick()
  expect(q("[role=alert]").textContent).toBe("玩法包或事件规则已变化，请重新核对并授权。")
  expect(agree()).toBeNull()
  expect(toggle().checked).toBe(false)
  expect(memory().checked).toBe(true)
  expect(dialog.outerHTML).not.toContain("private-registry")
  toggle().click()
  first.click()
  expect(grant).toHaveBeenCalledExactlyOnceWith("host", "room", true, ready.packPromptsRegistry)
  agree().click()
  await tick()
  expect(grant).toHaveBeenLastCalledWith("host", "room", true, next.packPromptsRegistry)
  expect(toggle().checked).toBe(true)
  expect(memory().checked).toBe(true)
})

it("retains focus on polls and allows revocation on protected branches despite late reads", async () => {
  const running = { ...active, running: true, packPromptsAvailable: false, packPromptsRegistry: "" }
  let finish!: (s: typeof running) => void
  read
    .mockResolvedValueOnce(running)
    .mockResolvedValueOnce({ ...running })
    .mockReturnValueOnce(
      new Promise(resolve => {
        finish = resolve
      }),
    )
  grant.mockResolvedValue({ ...running, running: false, packPromptsEnabled: false })
  await open()
  toggle().focus()
  await vi.advanceTimersByTimeAsync(1000)
  expect(document.activeElement).toBe(toggle())
  expect(toggle().checked).toBe(true)
  expect(toggle().disabled).toBe(false)
  expect(dialog.textContent).toContain("仍可关闭授权")
  await vi.advanceTimersByTimeAsync(1000)
  toggle().click()
  await tick()
  expect(grant).toHaveBeenCalledExactlyOnceWith("host", "room", false, "")
  finish(running)
  await tick()
  expect(toggle()).toBeNull()
  expect(memory().checked).toBe(true)
  expect(auto().checked).toBe(true)
})

it("retires the pending review on a memory change, close or private write failure", async () => {
  const start = { ...ready, memoryEnabled: true }
  read.mockResolvedValue(start)
  service.TavernSetDirectorMemory.mockResolvedValue(ready)
  grant.mockRejectedValue(new Error("private-registry-failure"))
  await open()
  toggle().click()
  const retired = agree()
  memory().click()
  await tick()
  retired.click()
  expect(grant).not.toHaveBeenCalled()
  expect(agree()).toBeNull()
  toggle().click()
  agree().click()
  await tick()
  expect(toggle().checked).toBe(false)
  expect(dialog.outerHTML).not.toContain("private-registry")
  toggle().click()
  dialog.close()
  agree().click()
  expect(grant).toHaveBeenCalledOnce()
})

it("localizes the grant and withdraws it when the current branch is no longer eligible", async () => {
  grant.mockRejectedValue(new Error("tavern/director-pack-prompts-unavailable"))
  try {
    for (const code of Object.keys(languages)) {
      await applyLanguage(code)
      read
        .mockResolvedValueOnce(ready)
        .mockResolvedValueOnce({ ...ready, packPromptsAvailable: false, packPromptsRegistry: "" })
      await open()
      toggle().click()
      expect(agree().textContent).toBe(tr("确认开启玩法包事件提示"))
      agree().click()
      await tick()
      expect(toggle()).toBeNull()
      expect(q("[role=alert]").textContent).toBe(tr("当前分支没有可授权的玩法包事件提示。"))
      dialog.close()
    }
  } finally {
    await applyLanguage("zh")
  }
})

it("cancels a manual run when revoking prompts and ignores its late result", async () => {
  read.mockResolvedValue(active)
  let finish!: (s: typeof active) => void
  const cancel = vi.fn()
  service.TavernRunDirector.mockReturnValue(
    Object.assign(
      new Promise(resolve => {
        finish = resolve
      }),
      { cancel },
    ),
  )
  grant.mockResolvedValue({ ...active, packPromptsEnabled: false })
  await open()
  q("button.primary").click()
  toggle().click()
  await tick()
  expect(cancel).toHaveBeenCalledOnce()
  expect(grant).toHaveBeenCalledExactlyOnceWith("host", "room", false, "")
  finish(active)
  await tick()
  expect(toggle().checked).toBe(false)
  expect(memory().checked).toBe(true)
  expect(auto().checked).toBe(true)
})

const setStateEvents = service.TavernSetDirectorPackStateEvents
const stateToggle = () => q(".tavern-pack-state-events-toggle")
const allowState = () => q<HTMLButtonElement>(".tavern-pack-state-events-confirm")
const eventStatus = () => q(".tavern-events strong small").textContent
const blocked = {
  pack: true,
  valid: false,
  executable: false,
  handlers: 0,
  pending: 0,
  issues: ["director_pack_state_disabled"],
}
const stateReady = {
  ...ready,
  packStateEventsAvailable: true,
  packStateEventsEnabled: false,
  packStateEventsRegistry: "private-state-registry",
  packPromptsAvailable: false,
  packPromptsRegistry: "",
  events: blocked,
}
const stateOnly = {
  ...stateReady,
  packStateEventsEnabled: true,
  packPromptsAvailable: true,
  packPromptsRegistry: "private-prompt-registry",
  events: { ...blocked, issues: ["director_pack_prompts_disabled"] },
}

it("grants state events before prompt delivery and never turns on auto director or copies the private registry", async () => {
  const output = { beat: "Old plan", notes: "", suggestions: [{ text: "Old choice", risk: "" }] }
  read.mockResolvedValue({ ...stateReady, output })
  setStateEvents.mockResolvedValue({ ...stateOnly, output, stale: true })
  grant.mockResolvedValue({
    ...stateOnly,
    stale: true,
    packPromptsEnabled: true,
    events: { ...blocked, executable: true, valid: true, issues: [] },
  })
  await open()
  expect(eventStatus()).toBe("状态事件未授权")
  expect(toggle()).toBeNull()
  expect(stateToggle().checked).toBe(false)
  expect(q(".tavern-suggestion")).not.toBeNull()
  stateToggle().click()
  expect(stateToggle().checked).toBe(false)
  expect(memory().disabled).toBe(true)
  const section = q(".tavern-pack-state-events")
  for (const text of [
    "本对话",
    "自动导演",
    "状态自动更新",
    "含提示",
    "当前状态定义的权限",
    "状态变化可能推进章节或解锁结局",
    "公开状态摘要",
    "主模型",
    "JSONL",
    "撤销事件提示授权",
    "不会补发",
  ])
    expect(section.textContent).toContain(text)
  expect(dialog.outerHTML).not.toContain("private-")
  const canceled = allowState()
  q(".tavern-pack-state-events button").click()
  expect(document.activeElement).toBe(stateToggle())
  stateToggle().click()
  canceled.click()
  expect(setStateEvents).not.toHaveBeenCalled()
  allowState().click()
  allowState().click()
  await tick()
  expect(setStateEvents).toHaveBeenCalledExactlyOnceWith("host", "room", true, stateReady.packStateEventsRegistry)
  expect(q(".tavern-suggestion")).toBeNull()
  expect(q(".tavern-beat").textContent).toBe("Old plan")
  expect(eventStatus()).toBe("提示未授权")
  expect(dialog.textContent).toContain("含提示的事件规则需要单独授权")
  expect(stateToggle().checked).toBe(true)
  expect(toggle().checked).toBe(false)
  expect(grant).not.toHaveBeenCalled()
  expect(dialog.outerHTML).not.toContain("private-")
  toggle().click()
  agree().click()
  await tick()
  expect(grant).toHaveBeenCalledExactlyOnceWith("host", "room", true, stateOnly.packPromptsRegistry)
  expect(eventStatus()).toBe("自动导演已关闭")
  expect(service.TavernSetDirector).not.toHaveBeenCalled()
  expect(service.TavernRunDirector).not.toHaveBeenCalled()
  expect(service.TavernSetDirectorMemory).not.toHaveBeenCalled()
})

it("distinguishes paused updates from revocation and keeps historical notices without replaying pending prompts", async () => {
  const history = {
    ...blocked,
    valid: true,
    notices: ["Saved notice"],
    effects: [{ type: "prompt", text: "private-body" }],
  }
  const on = { ...stateOnly, enabled: true, memoryEnabled: true, packPromptsEnabled: true }
  const paused = {
    ...on,
    running: true,
    packStateEventsAvailable: false,
    packStateEventsRegistry: "",
    packPromptsAvailable: false,
    packPromptsRegistry: "",
    events: history,
  }
  const running = {
    ...on,
    running: true,
    events: { ...history, handlers: 1, executable: true, issues: [], pending: 1 },
  }
  read.mockResolvedValueOnce(running).mockResolvedValueOnce(paused).mockResolvedValueOnce(running)
  setStateEvents.mockResolvedValueOnce({
    ...stateReady,
    enabled: true,
    memoryEnabled: true,
    stale: true,
    events: history,
  })
  await open()
  expect(eventStatus()).toBe("可执行")
  expect(q(".tavern-events dl").textContent).toContain("待发送提示1")
  stateToggle().focus()
  await vi.advanceTimersByTimeAsync(1000)
  expect(stateToggle()).toBe(document.activeElement)
  expect(eventStatus()).toBe("自动更新已关闭")
  expect(dialog.textContent).toContain("请在「状态」中开启自动更新")
  expect(stateToggle().checked).toBe(true)
  expect(toggle().checked).toBe(true)
  expect(dialog.textContent).not.toContain("private-")
  await vi.advanceTimersByTimeAsync(1000)
  expect(eventStatus()).toBe("可执行")
  expect(q(".tavern-events dl").textContent).toContain("待发送提示1")
  stateToggle().click()
  await tick()
  expect(setStateEvents).toHaveBeenCalledExactlyOnceWith("host", "room", false, "")
  expect(grant).not.toHaveBeenCalled()
  expect(toggle()).toBeNull()
  expect(stateToggle().checked).toBe(false)
  expect(auto().checked).toBe(true)
  expect(memory().checked).toBe(true)
  expect(eventStatus()).toBe("状态事件未授权")
  expect(dialog.textContent).not.toContain("请在「状态」中开启自动更新")
  expect(q(".tavern-events").textContent).toContain("Saved notice")
  expect(q(".tavern-events dl").textContent).toContain("待发送提示0")
  setStateEvents.mockResolvedValueOnce({
    ...stateOnly,
    enabled: true,
    stale: true,
    events: { ...history, issues: stateOnly.events.issues },
  })
  stateToggle().click()
  allowState().click()
  await tick()
  expect(toggle().checked).toBe(false)
  expect(eventStatus()).toBe("提示未授权")
  expect(grant).not.toHaveBeenCalled()
  expect(q(".tavern-events dl").textContent).toContain("待发送提示0")
})

it("rejects stale confirmations without retrying the write or disclosing protected history", async () => {
  const replacement = { ...stateReady, packStateEventsRegistry: "private-new" }
  const unavailable = { ...stateReady, packStateEventsAvailable: false, packStateEventsRegistry: "" }
  read
    .mockResolvedValueOnce(stateReady)
    .mockResolvedValueOnce(replacement)
    .mockResolvedValueOnce({
      ...unavailable,
      events: {
        ...blocked,
        valid: true,
        notices: ["private-notice"],
        issues: [...blocked.issues, "state-protected"],
      },
    })
  setStateEvents
    .mockRejectedValueOnce(new Error("tavern/director-pack-state-stale"))
    .mockRejectedValueOnce(new Error("tavern/director-pack-state-unavailable"))
  await open()
  stateToggle().click()
  const retired = allowState()
  retired.click()
  await tick()
  expect(q("[role=alert]").textContent).toBe("状态定义或玩法包事件已变化，请重新核对并授权。")
  expect(allowState()).toBeNull()
  stateToggle().click()
  retired.click()
  expect(setStateEvents).toHaveBeenCalledOnce()
  allowState().click()
  await tick()
  expect(setStateEvents).toHaveBeenLastCalledWith("host", "room", true, replacement.packStateEventsRegistry)
  expect(setStateEvents).toHaveBeenCalledTimes(2)
  expect(stateToggle()).toBeNull()
  expect(q("[role=alert]").textContent).toBe("当前分支无法授权玩法包事件修改状态。")
  expect(eventStatus()).toBe("无效或受保护")
  expect(q(".tavern-events dl")).toBeNull()
  expect(dialog.outerHTML).not.toContain("private-")
  expect(dialog.textContent).not.toContain("开启自动更新")
})

it("localizes the state permission and directs users to State only for paused updates", async () => {
  const paused = { ...stateReady, packStateEventsRegistry: "", packStateEventsAvailable: false }
  setStateEvents.mockRejectedValue(new Error("tavern/director-pack-state-unavailable"))
  try {
    for (const code of Object.keys(languages)) {
      await applyLanguage(code)
      read.mockResolvedValueOnce(stateReady).mockResolvedValueOnce(paused)
      await open()
      expect(eventStatus()).toBe(tr("状态事件未授权"))
      stateToggle().click()
      expect(allowState().textContent).toBe(tr("确认允许事件修改状态"))
      expect(q(".tavern-pack-state-events").textContent).toContain(
        tr(
          "回复正常完成后，酒馆先处理工具调用和普通规则，再由玩法包事件按当前状态定义的权限修改状态。状态变化可能推进章节或解锁结局。主模型可能收到更新后的公开状态摘要。状态和提示原文可能随对话导出到 JSONL，分享前请检查。",
        ),
      )
      allowState().click()
      await tick()
      expect(stateToggle()).toBeNull()
      expect(eventStatus()).toBe(tr("自动更新已关闭"))
      expect(q("[role=alert]").textContent).toBe(tr("当前分支无法授权玩法包事件修改状态。"))
      dialog.close()
    }
  } finally {
    await applyLanguage("zh")
  }
})

it("keeps revocation possible for paused grants and stops a prior prompt review", async () => {
  const both = { ...stateOnly, enabled: true, packPromptsEnabled: true }
  const paused = {
    ...both,
    events: blocked,
    packStateEventsAvailable: false,
    packStateEventsRegistry: "",
    packPromptsAvailable: false,
    packPromptsRegistry: "",
  }
  read.mockResolvedValueOnce(paused).mockResolvedValueOnce(stateOnly)
  setStateEvents
    .mockResolvedValueOnce({ ...paused, packStateEventsEnabled: false, packPromptsEnabled: false })
    .mockResolvedValueOnce(stateReady)
  await open()
  expect(stateToggle().disabled).toBe(false)
  expect(toggle().disabled).toBe(false)
  stateToggle().click()
  await tick()
  expect(setStateEvents).toHaveBeenCalledExactlyOnceWith("host", "room", false, "")
  expect(toggle()).toBeNull()
  expect(stateToggle()).toBeNull()
  expect(auto().checked).toBe(true)
  expect(eventStatus()).toBe("自动更新已关闭")
  dialog.close()
  await open()
  toggle().click()
  const retired = agree()
  stateToggle().click()
  await tick()
  retired.click()
  expect(grant).not.toHaveBeenCalled()
  expect(toggle()).toBeNull()
})
