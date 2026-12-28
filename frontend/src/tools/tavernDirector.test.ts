// @vitest-environment jsdom
import { afterEach, beforeAll, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage, languages, tr } from "../i18n"
import type { ToolContext } from "../shell"
import { tavern } from "./tavern"

const service = vi.hoisted(() => ({
  TavernShelf: vi.fn(),
  TavernPersonas: vi.fn(async () => ({ personas: [], defaultPersonaId: "" })),
  TavernChat: vi.fn(),
  TavernChange: vi.fn(),
  TavernSend: vi.fn(),
  TavernRegenerate: vi.fn(),
  TavernDirector: vi.fn(),
  TavernSetDirector: vi.fn(),
  TavernSetDirectorMemory: vi.fn(),
  TavernRunDirector: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))
vi.mock("./live2d", () => ({ live2d: () => undefined }))
vi.mock("@wailsio/runtime", () => ({ Events: { On: () => vi.fn() } }))

const room = {
  id: "room",
  user: "User",
  directorEnabled: false,
  messages: [{ role: "assistant", content: "Opening" }],
  branches: [{ node: 1, choices: [] }],
}
const idle = { enabled: false, every: 3, running: false, stale: false, updatedAt: 0 }
const success = {
  ...idle,
  updatedAt: 4000,
  output: {
    beat: "<img>the meeting",
    notes: "<script>private</script>",
    suggestions: ["  Listen  ", "Speak", "Wait"].map(text => ({ text, risk: "Delay" })),
  },
}
const primary = { endpoint: "https://main.invalid", model: "primary", key: "" }
const secondary = { endpoint: "https://helper.invalid", model: "secondary", key: "" }
const q = <T extends HTMLElement = HTMLInputElement>(selector: string) => document.querySelector<T>(selector)!
const draft = () => q<HTMLTextAreaElement>("textarea")
const auto = () => q(`dialog [aria-label="${tr("自动导演")}"]`)
const memory = () => q(".tavern-memory-toggle")
const agree = () => q<HTMLButtonElement>(".tavern-memory-confirm")
const every = () => q("[aria-label=每隔几轮生成]")
const panel = () => q<HTMLDialogElement>("dialog")
const button = (label: string) => [...document.querySelectorAll("button")].find(b => b.textContent === label)!
const tick = () => vi.advanceTimersByTimeAsync(0)
function helper() {
  q("[aria-label=辅助模型名称]").value = secondary.model
  q("[aria-label=辅助模型地址]").value = secondary.endpoint
}
async function open() {
  q(".tavern-director-open").click()
  await tick()
}

let dispose: ReturnType<typeof tavern.mount>
beforeAll(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
beforeEach(async () => {
  vi.useFakeTimers()
  service.TavernShelf.mockResolvedValue(
    ["a", "b"].map(id => ({ card: { id, name: id }, chats: [{ id: "room", updatedAt: 1 }] })),
  )
  service.TavernChat.mockResolvedValue(room)
  service.TavernDirector.mockResolvedValue(idle)
  service.TavernSetDirector.mockImplementation(async (_card, _id, enabled, every) => ({ ...idle, enabled, every }))
  service.TavernRunDirector.mockResolvedValue(success)
  const root = document.createElement("section")
  document.body.replaceChildren(root)
  dispose = tavern.mount(root, {} as ToolContext)
  await tick()
  q("input[type=url]").value = primary.endpoint
  q("[aria-label=模型名称]").value = primary.model
  draft().value = " Draft  "
})
afterEach(() => {
  dispose?.()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.resetAllMocks()
})

it("notifies before manual use, falls back to main, keeps notes private and appends just the suggestion", async () => {
  expect(service.TavernDirector).not.toHaveBeenCalled()
  await open()
  expect(service.TavernDirector).toHaveBeenCalledExactlyOnceWith("a", "room")
  expect(panel().textContent).toContain("最近 12 条可见消息")
  expect(panel().textContent).toContain("可能产生费用")
  expect(panel().textContent).toContain("私密笔记")
  expect(panel().textContent).toContain(primary.model)
  expect(memory()).toBeNull()
  expect(service.TavernRunDirector).not.toHaveBeenCalled()
  button("生成建议").click()
  await tick()
  expect(service.TavernRunDirector).toHaveBeenCalledExactlyOnceWith("a", "room", primary)
  expect(panel().querySelectorAll(".tavern-suggestion")).toHaveLength(3)
  expect(q(".tavern-suggestion small").textContent).toContain("Delay")
  expect(q<HTMLDetailsElement>("dialog details").open).toBe(false)
  expect(q("dialog details p").textContent).toBe(success.output.notes)
  expect(q(".tavern-beat").textContent).toBe(success.output.beat)
  expect(q("dialog img, dialog script")).toBeNull()
  q(".tavern-suggestion").click()
  expect(panel()).toBeNull()
  expect(draft().value).toBe(" Draft  \nListen")
  expect(document.activeElement).toBe(draft())
  expect(draft().selectionStart).toEqual(draft().value.length)
  expect(service.TavernSend).not.toHaveBeenCalled()
  expect(service.TavernSetDirector).not.toHaveBeenCalled()
})

it("validates whole turns, rereads changes, and passes helper credentials only for the current character", async () => {
  helper()
  const key = q(".tavern-helper input[type=password]")
  key.value = crypto.randomUUID()
  await open()
  expect(every().value).toBe("3")
  expect(panel().textContent).not.toContain(key.value)
  for (const value of ["0", "2.5", "1001", ""]) {
    every().value = value
    button("保存频率").click()
  }
  expect(service.TavernSetDirector).not.toHaveBeenCalled()
  every().value = "1"
  button("保存频率").click()
  await tick()
  expect(service.TavernSetDirector).toHaveBeenCalledExactlyOnceWith("a", "room", false, 1)
  service.TavernChat.mockResolvedValue({ ...room, directorEnabled: true })
  every().value = "1000"
  auto().click()
  await tick()
  expect(service.TavernSetDirector).toHaveBeenLastCalledWith("a", "room", true, 1000)
  expect(q(".tavern-director-open").textContent).toContain("自动")
  expect(service.TavernChat).toHaveBeenCalledTimes(3)
  expect(draft().value).toBe(" Draft  ")
  expect(service.TavernRunDirector).not.toHaveBeenCalled()
  button("生成建议").click()
  await tick()
  expect(service.TavernRunDirector).toHaveBeenCalledExactlyOnceWith("a", "room", { ...secondary, key: key.value })
  panel().close()
  service.TavernSend.mockResolvedValue({ ...room, directorEnabled: true })
  button("发送").click()
  await tick()
  expect(service.TavernSend).toHaveBeenCalledExactlyOnceWith(
    "a",
    "room",
    " Draft  ",
    expect.any(String),
    primary,
    { ...secondary, key: key.value },
  )
  service.TavernRegenerate.mockResolvedValue({ ...room, directorEnabled: true })
  button("重新生成").click()
  await tick()
  expect(service.TavernRegenerate).toHaveBeenCalledExactlyOnceWith("a", "room", 1, expect.any(String), primary, {
    ...secondary,
    key: key.value,
  })
  const cards = q<HTMLSelectElement>("[aria-label=选择角色]")
  cards.value = "b"
  cards.dispatchEvent(new Event("change"))
  await tick()
  expect(q("[aria-label=辅助模型名称]").value + q("[aria-label=辅助模型地址]").value + key.value).toBe("")
  await open()
  button("生成建议").click()
  expect(service.TavernRunDirector).toHaveBeenLastCalledWith("b", "room", primary)
})

it("requests separate consent per chat and forgets previous suggestions and notes on a memory change", async () => {
  service.TavernDirector.mockResolvedValue({ ...success, memoryEnabled: false, memoryCount: 3 })
  service.TavernSetDirectorMemory.mockResolvedValue({
    ...idle, updatedAt: success.updatedAt, memoryEnabled: true, memoryCount: 3,
  })
  await open()
  const oldChoice = q(".tavern-suggestion")
  expect(memory().checked).toBe(false)
  expect(q(".tavern-memory").textContent).toContain("导演记忆 · 3 条")
  memory().click()
  expect(memory().checked).toBe(false)
  for (const warning of [
    "授权适用于本对话的所有分支",
    "即使没有导演计划",
    "辅助模型可收到记忆标题和标识",
    "主回复模型可收到命中、常驻或预取的记忆正文",
    "世界书宏可修改变量",
    "仍可能随对话导出",
  ])
    expect(q(".tavern-memory").textContent).toContain(warning)
  const canceled = agree()
  button("取消").click()
  canceled.click()
  expect(service.TavernSetDirectorMemory).not.toHaveBeenCalled()
  expect(agree()).toBeNull()
  memory().click()
  agree().click()
  agree().click()
  await tick()
  expect(service.TavernSetDirectorMemory).toHaveBeenCalledExactlyOnceWith("a","room",true)
  expect(memory().checked).toBe(true)
  expect(auto().checked).toBe(false)
  expect(panel().querySelector(".tavern-notes, .tavern-suggestion, .tavern-beat")).toBeNull()
  oldChoice.click()
  expect(draft().value).toBe(" Draft  ")
  expect(service.TavernSetDirector).not.toHaveBeenCalled()
  expect(service.TavernRunDirector).not.toHaveBeenCalled()
  expect(service.TavernSend).not.toHaveBeenCalled()
  panel().close()
  const cards = q<HTMLSelectElement>("[aria-label=选择角色]")
  cards.value = "b"
  cards.dispatchEvent(new Event("change"))
  await tick()
  await open()
  expect(memory().checked).toBe(false)
  memory().click()
  const retired = agree()
  panel().close()
  retired.click()
  expect(service.TavernSetDirectorMemory).toHaveBeenCalledOnce()
})

it("allows revocation for a protected chat even with no active entries and ignores the old automatic poll", async () => {
  const active = { ...success, enabled: true, memoryEnabled: true, memoryCount: 0, running: true, failure: "tavern/director-protected" }
  let finish!: (value: typeof active) => void
  service.TavernDirector.mockResolvedValueOnce(active).mockReturnValueOnce(new Promise(done => (finish = done)))
  service.TavernSetDirectorMemory.mockResolvedValue({ ...idle, enabled: true, memoryEnabled: false, memoryCount: 0 })
  await open()
  await vi.advanceTimersByTimeAsync(1000)
  expect(memory().checked).toBe(true)
  expect(memory().disabled).toBe(false)
  every().value = "0"
  memory().click()
  await tick()
  expect(service.TavernSetDirectorMemory).toHaveBeenCalledExactlyOnceWith("a", "room", false)
  finish(active)
  await vi.advanceTimersByTimeAsync(2000)
  expect(memory()).toBeNull()
  expect(panel().querySelector(".tavern-notes")).toBeNull()
  expect(auto().checked).toBe(true)
  expect(service.TavernDirector).toHaveBeenCalledTimes(2)
  expect(service.TavernSetDirector).not.toHaveBeenCalled()
})

it("stops a manual run on revocation and never displays its late successful result", async () => {
  const active = { ...success, memoryEnabled: true, memoryCount: 2 }
  service.TavernDirector.mockResolvedValue(active)
  let finish!: (value: typeof active) => void
  const cancel = vi.fn()
  service.TavernRunDirector.mockReturnValue(Object.assign(new Promise(done => (finish = done)), { cancel }))
  service.TavernSetDirectorMemory.mockResolvedValue({ ...idle, memoryEnabled: false, memoryCount: 2 })
  await open()
  button("生成建议").click()
  expect(auto().disabled).toBe(true)
  expect(memory().disabled).toBe(false)
  memory().click()
  await tick()
  expect(cancel).toHaveBeenCalledOnce()
  finish(active)
  await tick()
  expect(memory().checked).toBe(false)
  expect(panel().querySelector(".tavern-notes, .tavern-suggestion, .tavern-beat")).toBeNull()
  expect(button("生成建议").disabled).toBe(false)
})

it("localizes consent and an expired grant without changing the automatic director", async () => {
  service.TavernDirector.mockResolvedValue({ ...idle, enabled: true, memoryCount: 1, memoryEnabled: false })
  service.TavernSetDirectorMemory.mockRejectedValue(new Error("tavern/director-memory-unavailable"))
  try {
    for (const code of Object.keys(languages)) {
      await applyLanguage(code)
      await open()
      memory().click()
      expect(agree().textContent).toBe(tr("确认开启导演记忆"))
      agree().click()
      await tick()
      expect(memory().checked).toBe(false)
      expect(auto().checked).toBe(true)
      expect(q("dialog [role=alert]").textContent).toBe(tr("当前对话没有可用的导演记忆。"))
      panel().close()
    }
  } finally {
    await applyLanguage("zh")
  }
})

it("keeps the confirmed grant on storage failure and does not print raw errors", async () => {
  service.TavernDirector.mockResolvedValue({ ...idle, memoryEnabled: true, memoryCount: 1 })
  service.TavernSetDirectorMemory.mockRejectedValue(new Error("private-memory-text"))
  await open()
  memory().click()
  await tick()
  expect(memory().checked).toBe(true)
  expect(memory().disabled).toBe(false)
  expect(q("dialog [role=alert]").textContent).toContain("操作失败")
  expect(panel().textContent).not.toContain("private-memory-text")
})

it("keeps the last success readable on failure but withholds suggestions for an earlier branch", async () => {
  service.TavernDirector.mockResolvedValue({ ...success, stale: true })
  service.TavernRunDirector.mockRejectedValue(new Error("tavern/director-protected"))
  await open()
  button("生成建议").click()
  await tick()
  expect(panel().textContent).toContain("受保护")
  expect(panel().textContent).toContain("仅供参考")
  expect(panel().textContent).toContain(success.output.beat)
  expect(panel().textContent).toContain(success.output.notes)
  expect(q(".tavern-suggestion")).toBeNull()
  expect(button("生成建议").disabled).toBe(false)
})

it("polls only while an automatic run is active and the panel stays open", async () => {
  const running = { ...idle, enabled: true, running: true }
  service.TavernDirector.mockResolvedValueOnce(running).mockResolvedValue({
    ...success,
    enabled: true,
    failure: "tavern/invalid-director-output",
  })
  await open()
  expect(auto().disabled).toBe(false)
  expect(button("生成建议").disabled).toBe(true)
  await vi.advanceTimersByTimeAsync(4000)
  expect(service.TavernDirector).toHaveBeenCalledTimes(2)
  expect(panel().textContent).toContain("返回的格式无效")
  expect(q(".tavern-suggestion")).not.toBeNull()
  panel().close()
  service.TavernDirector.mockResolvedValue(running)
  await open()
  panel().close()
  await vi.advanceTimersByTimeAsync(2000)
  expect(service.TavernDirector).toHaveBeenCalledTimes(3)
})

it("ignores a late poll after switching auto off", async () => {
  const running = { ...idle, enabled: true, running: true }
  let finish!: (value: typeof running) => void
  service.TavernDirector.mockResolvedValueOnce(running).mockReturnValueOnce(
    new Promise(resolve => (finish = resolve)),
  )
  await open()
  await vi.advanceTimersByTimeAsync(1000)
  auto().click()
  await tick()
  expect(service.TavernSetDirector).toHaveBeenCalledExactlyOnceWith("a", "room", false, 3)
  finish(running)
  await vi.advanceTimersByTimeAsync(2000)
  expect(auto().checked).toBe(false)
  expect(service.TavernDirector).toHaveBeenCalledTimes(2)
})

it.each(["stop", "close"])("cancels a manual request once on %s without changing the draft", async mode => {
  let reject!: (error: Error) => void
  const cancel = vi.fn(() => reject(new Error("cancelled")))
  service.TavernRunDirector.mockReturnValue(Object.assign(new Promise((_, fail) => (reject = fail)), { cancel }))
  await open()
  button("生成建议").click()
  expect(auto().disabled).toBe(true)
  if (mode === "stop") {
    q("dialog .primary + button").click()
    await tick()
    expect(q("dialog [role=status]").textContent).toBe("已停止生成")
    expect(button("生成建议").disabled).toBe(false)
  }
  panel().close()
  await tick()
  expect(cancel).toHaveBeenCalledOnce()
  expect(draft().value).toBe(" Draft  ")
  expect(service.TavernDirector).toHaveBeenCalledTimes(mode === "stop" ? 2 : 1)
})

it("shows story progress before a director run and reads it back even if the last run time has not changed", async () => {
  const story = {
    valid: true,
    executable: true,
    automaticEnabled: false,
    currentActIndex: 1,
    currentActId: "bay",
    currentAct: { title: "Harbor <img>", goal: "Ask {{user}} about the tide", minTurns: 1, maxTurns: 8 },
    actTurns: 2,
    completed: false,
    unlockedEndings: ["calm", "sunrise"],
    changes: [{ path: "/actTurns", oldExists: true, newExists: true, old: 1, new: 2 }],
    effects: [{ source: "story", type: "unlock", kind: "ending", id: "sunrise", title: "Sunrise" }],
  }
  service.TavernDirector.mockResolvedValue({ ...idle, story })
  service.TavernSetDirector.mockResolvedValue({
    ...idle,
    enabled: true,
    story: { ...story, automaticEnabled: true },
  })
  await open()
  const progress = q(".tavern-story")
  expect(progress.textContent).toContain("第 2 章 · Harbor <img>")
  expect(progress.textContent).toContain("目标 · Ask {{user}} about the tide")
  expect(progress.textContent).toContain("本章轮数 · 1 → 2 · 至少 1 轮 · 最多 8 轮")
  expect(progress.textContent).toContain("自动推进已关闭")
  expect(progress.textContent).not.toContain("旧版存档")
  expect([...progress.querySelectorAll("li")].map(li => li.textContent)).toEqual(["calm", "Sunrise"])
  expect(progress.querySelector("img")).toBeNull()
  expect(panel().textContent).toContain("章节目标和已解锁结局的标识")
  auto().click()
  await tick()
  expect(progress.querySelector("strong small")!.textContent).toBe("自动推进")
  expect(service.TavernRunDirector).not.toHaveBeenCalled()
  expect(draft().value).toBe(" Draft  ")
})

it.each([true, false])("marks legacy progress separately from automatic advancement (completed %s)", async completed => {
  const story = {
    historical: true,
    valid: true,
    automaticEnabled: !completed,
    currentActIndex: 1,
    currentAct: { title: "Tide" },
    actTurns: 4,
    completed,
    unlockedEndings: ["sunrise"],
  }
  service.TavernDirector.mockResolvedValue({ ...idle, enabled: story.automaticEnabled, story })
  await open()
  const heading = q(".tavern-story strong").textContent
  expect(heading).toContain("旧版存档")
  expect(heading).not.toContain("自动推进")
  expect(heading.includes("已完成")).toBe(completed)
  const progress = q(".tavern-story").textContent
  expect(progress).toContain("第 2 章 · Tide")
  expect(progress).toContain("本章轮数 · 4")
  expect(progress).toContain("sunrise")
  expect(progress).toContain("当前剧情与存档一致，且已开启自动导演，才能在完整回复后继续")
  expect(service.TavernSetDirector).not.toHaveBeenCalled()
  expect(service.TavernRunDirector).not.toHaveBeenCalled()
})

it("keeps zero turns and chapter identifiers, masks secrets and ignores unknown effects and changes", async () => {
  const story = {
    valid: true,
    currentActId: "home",
    actTurns: 0,
    completed: true,
    currentAct: { goal: "token=example", title: { unsafe: "internal" } },
    changes: [{ path: "/private", old: "internal" }],
    effects: [
      { source: "story", type: "advance", reason: "maximum" },
      { type: "other", title: "internal" },
    ],
    runtime: { hidden: "internal" },
  }
  service.TavernDirector.mockResolvedValue({ ...success, story })
  await open()
  const content = q(".tavern-story").textContent
  expect(content).toContain("已完成")
  expect(content).toContain("home")
  expect(content).toContain("本章轮数 · 0")
  expect(content).toContain("本轮达到章节轮数上限。")
  expect(content).not.toMatch(/example|internal|object Object/)
  expect(q(".tavern-suggestion")).not.toBeNull()
})

it("explains broken chapter and ending conditions without printing expressions or raw state", async () => {
  const story = {
    historical: true,
    valid: false,
    runtime: { state: "internal" },
    currentAct: { title: "internal" },
    issues: [
      { code: "story_condition", path: "/acts/0/when", cause: { expr: "internal" } },
      { code: "story_condition", path: "/endings/2/when", message: "internal" },
      { code: "story_annotation", kind: "unknown", path: "/internal" },
      { code: "internal", message: "<script>internal</script>" },
    ],
  }
  service.TavernDirector.mockResolvedValue({ ...idle, story })
  service.TavernRunDirector.mockResolvedValue({ ...success, story: null })
  await open()
  const progress = q(".tavern-story")
  expect(progress.textContent).toContain("剧情进度不可用。")
  expect(progress.textContent).not.toContain("旧版存档")
  expect(progress.textContent).toContain("第 1 章的推进条件无效。")
  expect(progress.textContent).toContain("第 3 个结局的解锁条件无效。")
  expect(progress.innerHTML).not.toMatch(/internal|script/)
  button("生成建议").click()
  await tick()
  expect(progress.childNodes).toHaveLength(0)
})

const events = {
  valid: true,
  executable: true,
  handlers: 4,
  consumed: 7,
  fired: 2,
  pending: 0,
  notices: ["At the harbor"],
  unlocks: ["Sunrise"],
  issues: [],
}

it("reads event counters and local effects for the selected branch independently of the last director run", async () => {
  const choices = [
    { node: 1, label: "Bay" },
    { node: 2, label: "Forest" },
  ]
  const snapshot = { ...idle, events, enabled: true }
  service.TavernDirector.mockResolvedValueOnce({ ...idle, events }).mockResolvedValueOnce({
    ...snapshot,
    events: { ...events, consumed: 1, fired: 0, pending: 3, notices: [], unlocks: ["Trail"] },
  })
  service.TavernSetDirector.mockResolvedValueOnce(snapshot)
  service.TavernChat.mockResolvedValueOnce({ ...room, directorEnabled: true, branches: [{ node: 1, choices }] })
  service.TavernChange.mockResolvedValueOnce({ ...room, directorEnabled: true, branches: [{ node: 2, choices }] })
  await open()
  const summary = q(".tavern-events")
  expect(summary.textContent).toContain("角色卡事件 · 当前分支")
  expect(summary.textContent).toContain("自动导演已关闭")
  expect(summary.textContent).toContain("提示可能发送给主模型")
  expect(summary.textContent).toContain("关闭期间不执行事件规则")
  expect([...summary.querySelectorAll("dd")].map(field => field.textContent)).toEqual(["4", "7", "2", "0"])
  expect([...summary.querySelectorAll("li")].map(item => item.textContent)).toEqual(["At the harbor", "Sunrise"])
  expect(summary.querySelector("button, input, textarea, a")).toBeNull()
  auto().click()
  await tick()
  expect(summary.querySelector("strong small")!.textContent).toBe("可执行")
  panel().close()
  const select = q<HTMLSelectElement>("[aria-label=切换分支]")
  select.value = "2"
  select.dispatchEvent(new Event("change"))
  await tick()
  expect(service.TavernChange).toHaveBeenCalledExactlyOnceWith("a", "room", 2, "select", "")
  await open()
  const next = q(".tavern-events")
  expect([...next.querySelectorAll("dd")].map(field => field.textContent)).toEqual(["4", "1", "0", "3"])
  expect(next.textContent).toContain("Trail")
  expect(next.textContent).not.toMatch(/harbor|Sunrise|当前消息的本地通知/)
  expect(service.TavernRunDirector).not.toHaveBeenCalled()
  expect(service.TavernSend).not.toHaveBeenCalled()
  expect(draft().value).toBe(" Draft  ")
})

it("shows safe issue codes alongside usable handlers without exposing prompts, proposals or state", async () => {
  service.TavernDirector.mockResolvedValue({
    ...success,
    enabled: true,
    output: { ...success.output, events: [{ name: "raw-marker", data: "raw-marker" }] },
    events: {
      ...events,
      notices: ["<img> {{user}} token=private-marker", { text: "raw-marker" }],
      unlocks: ["<a>Gate</a>", "password=private-marker"],
      issues: ["card_event_duplicate_id", "card_event_duplicate_id", "/raw-marker", { message: "raw-marker" }],
      pendingPrompts: [{ text: "raw-marker" }],
      runtime: { state: "raw-marker" },
      effects: [{ type: "prompt", text: "raw-marker" }],
    },
  })
  await open()
  const summary = q(".tavern-events")
  expect(summary.textContent).toContain("可执行")
  expect(summary.textContent).toContain("<img> {{user}} token=••••••")
  expect(summary.textContent).toContain("<a>Gate</a>")
  expect(summary.querySelector(".problem")!.textContent).toBe("问题码 · card_event_duplicate_id")
  expect(panel().innerHTML).not.toMatch(/raw-marker|private-marker|object Object/)
  expect(summary.querySelector("img, a")).toBeNull()
})

it("keeps pack proposals out of branch results and replaces wire names echoed by the director", async () => {
  const wire = "dshgo.pack.event:" + "a0".repeat(32)
  const outcome = {
    ...events,
    pack: true,
    handlers: 2,
    consumed: 1,
    fired: 0,
    notices: ["到港 " + wire, "token=private-marker"],
    unlocks: ["地图 " + wire + ":2"],
    issues: ["pack_runtime_events", "pack_runtime_events", "/private-marker"],
  }
  service.TavernDirector.mockResolvedValue({
    ...success,
    enabled: true,
    events: outcome,
    output: {
      beat: "计划 " + wire,
      notes: wire + ":1",
      suggestions: [{ text: "尝试 " + wire, risk: wire + ":3" }],
      events: [
        { name: wire, data: "private-marker" },
        { name: "group.speaker", data: "private-marker" },
        { name: "private-marker", data: wire },
      ],
    },
  })
  await open()
  const summary = q(".tavern-events")
  expect(summary.textContent).toContain("玩法包事件 · 当前分支")
  expect(summary.textContent).toContain("本地通知")
  expect(summary.textContent).not.toMatch(/角色卡|发送给主模型|group.speaker/)
  expect([...summary.querySelectorAll("dd")].map(field => field.textContent)).toEqual(["2", "1", "0", "0"])
  expect([...summary.querySelectorAll("li")].map(field => field.textContent)).toEqual([
    "到港 玩法包事件",
    "token=••••••",
    "地图 玩法包事件",
  ])
  expect(summary.querySelector(".problem")?.textContent).toBe("问题码 · pack_runtime_events")
  expect(panel().innerHTML).not.toMatch(/dshgo\.pack|a0a0|group\.speaker|private-marker/)
  expect(q(".tavern-beat").textContent).toBe("计划 玩法包事件")
  expect(q("dialog .tavern-notes p").textContent).toBe("玩法包事件")
  expect(q(".tavern-suggestion small").textContent).toBe("风险 · 玩法包事件")
  q(".tavern-suggestion").click()
  expect(draft().value).toBe(" Draft  \n尝试 玩法包事件")
  expect(service.TavernSend).not.toHaveBeenCalled()
})

it("localizes a selector in an older plan without inventing effects or showing speaker proposals", async () => {
  const wire = "dshgo.pack.event:" + "ab".repeat(32)
  service.TavernDirector.mockResolvedValue({
    ...success,
    stale: true,
    output: { ...success.output, beat: wire, events: [{ name: "group.speaker", data: "private-marker" }] },
  })
  try {
    for (const code of Object.keys(languages)) {
      await applyLanguage(code)
      await open()
      expect(q(".tavern-beat").textContent).toBe(tr("玩法包事件"))
      expect(q(".tavern-events").childNodes).toHaveLength(0)
      expect(q(".tavern-suggestion")).toBeNull()
      expect(panel().textContent).not.toMatch(/group\.speaker|private-marker|dshgo\.pack/)
      panel().close()
    }
  } finally {
    await applyLanguage("zh")
  }
})

it("suppresses protected counters and clears pack effects even when the last plan has not changed", async () => {
  const active = { ...success, running: true, enabled: true }
  const pack = { ...events, pack: true }
  service.TavernDirector.mockResolvedValueOnce({ ...active, events: pack })
    .mockResolvedValueOnce({
      ...active,
      events: { ...pack, valid: false, issues: ["state-protected", "unknown-marker", "state-protected"] },
    })
    .mockResolvedValueOnce({ ...success, events })
  await open()
  const summary = q(".tavern-events")
  expect(summary.querySelectorAll("dd")).toHaveLength(4)
  expect(summary.textContent).toContain("At the harbor")
  await vi.advanceTimersByTimeAsync(1000)
  expect(summary.querySelector("dl, ul")).toBeNull()
  expect(summary.textContent).toContain("问题码 · state-protected")
  expect(summary.textContent).not.toMatch(/unknown-marker|harbor|Sunrise/)
  await vi.advanceTimersByTimeAsync(1000)
  expect(summary.textContent).toContain("角色卡事件 · 当前分支")
  expect(summary.textContent).not.toMatch(/玩法包|state-protected/)
})

it("distinguishes protected data from historical counters and clears the panel without a summary", async () => {
  const running = { ...idle, enabled: true, running: true }
  service.TavernDirector.mockResolvedValueOnce({
    ...running,
    events: { ...events, valid: false, pending: ["raw-marker"], issues: ["director_protected"] },
  })
    .mockResolvedValueOnce({ ...running, events: { ...events, executable: false } })
    .mockResolvedValueOnce({ ...idle, events: null })
  await open()
  const summary = q(".tavern-events")
  expect(summary.textContent).toContain("无效或受保护")
  expect(summary.textContent).toContain("director_protected")
  expect(summary.querySelector("dl")).toBeNull()
  expect(summary.textContent).not.toMatch(/raw-marker|harbor|Sunrise/)
  await vi.advanceTimersByTimeAsync(1000)
  expect(summary.textContent).toContain("未配置事件规则")
  expect(summary.textContent).not.toContain("director_protected")
  await vi.advanceTimersByTimeAsync(1000)
  expect(summary.childNodes).toHaveLength(0)
})

it("distinguishes missing prompt consent from blocked packs and keeps only valid historical effects", async () => {
  const issue = "director_pack_prompts_disabled"
  const pack = { ...events, pack: true, valid: false, executable: false, handlers: 0, issues: [issue] }
  const poll = { ...idle, enabled: true, running: true }
  service.TavernDirector.mockResolvedValueOnce({ ...poll, events: pack })
    .mockResolvedValueOnce({ ...poll, events: { ...pack, valid: true } })
    .mockResolvedValueOnce({ ...poll, events: { ...pack, valid: true, executable: true, handlers: 1 } })
    .mockResolvedValueOnce({ ...poll, events: { ...pack, issues: [issue, "gameplay_state_unavailable"] } })
    .mockResolvedValueOnce({ ...poll, events: { ...pack, valid: true, issues: ["director_protected", issue] } })
    .mockResolvedValueOnce({ ...idle, events: { ...pack, valid: true, issues: [issue, "state-protected"] } })
  await open()
  const status = () => q(".tavern-events strong small").textContent
  const summary = q(".tavern-events")
  expect(status()).toBe("提示未授权")
  expect(summary.querySelector("ul")).toBeNull()
  await vi.advanceTimersByTimeAsync(1000)
  expect(status()).toBe("提示未授权")
  expect(summary.textContent).toContain("At the harbor")
  await vi.advanceTimersByTimeAsync(1000)
  expect(status()).toBe("可执行")
  await vi.advanceTimersByTimeAsync(1000)
  expect(status()).toBe("无效或受保护")
  for (const code of ["director_protected", "state-protected"]) {
    await vi.advanceTimersByTimeAsync(1000)
    expect(status()).toBe("无效或受保护")
    expect(summary.textContent).toContain(code)
    expect(summary.querySelector("dl, ul")).toBeNull()
  }
})
