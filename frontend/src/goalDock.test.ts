// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { rpc, subscribe } from "./api"
import { GoalDock } from "./goalDock"
import { applyLanguage, languages, tr } from "./i18n"
import type { Goal } from "./tools/taskGoal"

vi.mock("./api", () => ({ rpc: vi.fn(), subscribe: vi.fn() }))
const goal: Goal = {
  id: "g",
  revision: 1,
  phase: "active",
  objective: "\n\n First line  \nDo this too.",
  roundsStarted: 2,
  maxGoalRounds: 5,
}
const target = { agentId: "s", scope: "current" }
let dock: GoalDock
let off: () => void
const change = () => vi.mocked(subscribe).mock.calls.at(-1)![2](true)
const sheet = () => document.querySelector<HTMLDialogElement>("dialog.goal-sheet[open]")
const action = (label: string) =>
  [...document.querySelectorAll("dialog[open] button")].find(b => b.textContent === label) as
    HTMLButtonElement | undefined
const tick = () => new Promise<void>(resolve => setTimeout(resolve, 0))

beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    if (!this.open) return
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  off = vi.fn()
  vi.mocked(subscribe).mockReturnValue(off)
  vi.mocked(rpc).mockResolvedValue(goal)
  dock = new GoalDock()
  document.body.append(dock.root)
})
afterEach(async () => {
  dock.close()
  document.body.replaceChildren()
  vi.restoreAllMocks()
  vi.resetAllMocks()
  await applyLanguage("zh")
})

it("tracks only the bound goal and activation, without a second watcher when the sheet opens", async () => {
  vi.mocked(rpc).mockResolvedValueOnce(null)
  dock.bind("s", "")
  expect(subscribe).not.toHaveBeenCalled()
  dock.bind("s", "current")
  dock.bind("s", "current")
  await tick()
  expect(subscribe).toHaveBeenCalledExactlyOnceWith(
    "goal",
    target,
    expect.any(Function),
    expect.any(Function),
    undefined,
    expect.any(Function),
  )
  expect(rpc).toHaveBeenCalledExactlyOnceWith("goals/get", target)
  expect(dock.root.hidden).toBe(true)
  await change()
  expect(dock.root.hidden).toBe(false)
  expect(dock.root.textContent).toBe("目标First line")
  expect(dock.root.getAttribute("aria-label")).toContain("进行中")
  dock.root.click()
  expect(sheet()?.querySelector("textarea")?.value).toBe(goal.objective)
  expect(sheet()?.textContent).toContain("自动轮次 2 / 5")
  expect(action("暂停")).toBeDefined()
  expect(action("标记完成")).toBeUndefined()
  expect(subscribe).toHaveBeenCalledOnce()
  vi.mocked(rpc).mockResolvedValueOnce({ ...goal, activation: "disarmed" })
  await change()
  expect(dock.root.textContent).toContain("已暂停")
  expect(action("暂停")).toBeUndefined()
  expect(action("继续")).toBeDefined()
  vi.mocked(rpc).mockResolvedValueOnce({
    ...goal,
    phase: "blocked",
    blockedReason: { message: "needs input" },
  })
  await change()
  expect(action("暂停")).toBeUndefined()
  expect(action("继续")).toBeUndefined()
  expect(dock.root.textContent).toContain("受阻")
  expect(sheet()?.textContent).toContain("needs input")
  vi.mocked(rpc).mockResolvedValueOnce({ ...goal, phase: "complete" })
  await change()
  expect(sheet()).toBeNull()
  expect(dock.root.hidden).toBe(true)
  expect(dock.root.textContent).toBe("")
  expect(dock.root.hasAttribute("aria-label")).toBe(false)
})

it("keeps host revisions, saves only the objective, pauses once and confirms before clearing", async () => {
  dock.bind("s", "current")
  await tick()
  dock.root.click()
  const text = sheet()!.querySelector("textarea")!
  text.value = " new goal "
  const edited = { ...goal, revision: 2, objective: "new goal" }
  vi.mocked(rpc).mockResolvedValueOnce(goal).mockResolvedValueOnce(edited)
  action("保存修改")!.click()
  await tick()
  expect(rpc).toHaveBeenNthCalledWith(2, "goals/edit", {
    ...target,
    ref: { id: "g", revision: 1 },
    request: { objective: "new goal" },
  })
  expect(rpc).toHaveBeenLastCalledWith("goals/get", target)
  expect(dock.root.textContent).toContain("new goal")
  const paused = { ...edited, revision: 3, phase: "paused" }
  vi.mocked(rpc).mockResolvedValueOnce(null).mockResolvedValueOnce(paused)
  const pause = action("暂停")!
  pause.click()
  pause.click()
  await tick()
  expect(rpc).toHaveBeenNthCalledWith(4, "goals/pause", { ...target, ref: { id: "g", revision: 2 } })
  expect(dock.root.textContent).toContain("已暂停")
  const resumed = { ...edited, revision: 4 }
  vi.mocked(rpc).mockResolvedValueOnce(null).mockResolvedValueOnce(resumed)
  action("继续")!.click()
  await tick()
  expect(rpc).toHaveBeenNthCalledWith(6, "goals/resume", { ...target, ref: { id: "g", revision: 3 } })
  action("清除目标")!.click()
  action("取消")!.click()
  await tick()
  expect(rpc).toHaveBeenCalledTimes(7)
  vi.mocked(rpc).mockResolvedValueOnce(null).mockResolvedValueOnce(null)
  action("清除目标")!.click()
  action("确定")!.click()
  await tick()
  expect(rpc).toHaveBeenNthCalledWith(8, "goals/clear", { ...target, ref: { id: "g", revision: 4 } })
  expect(rpc).toHaveBeenLastCalledWith("goals/get", target)
  expect(dock.root.hidden).toBe(true)
  expect(document.querySelector("dialog[open]")).toBeNull()
})

it("rejects late reads, confirmations and edits on another snapshot, even with the same ID", async () => {
  let finish!: (value: Goal) => void
  vi.mocked(rpc).mockReturnValueOnce(new Promise(resolve => (finish = resolve)))
  dock.bind("s", "old")
  const old = vi.mocked(subscribe).mock.calls[0][2]
  dock.bind("s", "current")
  await tick()
  finish({ ...goal, objective: "old host" })
  old(true)
  await tick()
  expect(dock.root.textContent).not.toContain("old host")
  dock.root.click()
  const editor = sheet()!.querySelector("textarea")!
  editor.value = "dirty"
  const save = action("保存修改")!
  action("清除目标")!.click()
  const confirm = action("确定")!
  dock.bind("s", "later")
  save.click()
  confirm.click()
  await tick()
  expect(off).toHaveBeenCalledTimes(2)
  expect(document.querySelector("dialog[open]")).toBeNull()
  expect(rpc).toHaveBeenCalledTimes(3)
  dock.root.click()
  expect(sheet()?.querySelector("textarea")?.value).toBe(goal.objective)
})

it("tears down on hide, keeps drafts only for this scope, and never loses an open editor to goalBar", async () => {
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(false)
  dock.setHidden(true)
  dock.bind("s", "current")
  expect(rpc).not.toHaveBeenCalled()
  dock.setHidden(false)
  await tick()
  dock.root.click()
  const text = sheet()!.querySelector("textarea")!
  text.value = "draft"
  dock.setHidden(true)
  expect(dock.root.hidden).toBe(true)
  expect(sheet()?.open).toBe(true)
  sheet()!.close()
  expect(off).toHaveBeenCalledOnce()
  dock.setHidden(false)
  await tick()
  dock.root.click()
  expect(sheet()?.querySelector("textarea")?.value).toBe("draft")
  hidden.mockReturnValue(true)
  document.dispatchEvent(new Event("visibilitychange"))
  expect(sheet()).toBeNull()
  expect(dock.root.hidden).toBe(true)
  expect(off).toHaveBeenCalledTimes(2)
  hidden.mockReturnValue(false)
  document.dispatchEvent(new Event("visibilitychange"))
  await tick()
  expect(dock.root.hidden).toBe(false)
  dock.close()
  document.dispatchEvent(new Event("visibilitychange"))
  expect(subscribe).toHaveBeenCalledTimes(3)
  expect(off).toHaveBeenCalledTimes(3)
})

it("masks the entire objective before taking its headline, and cannot rewrite redacted text", async () => {
  vi.mocked(rpc).mockResolvedValue({
    ...goal,
    objective: "\n<img> token=fixture\npassword=fixture",
    phase: "blocked",
    blockedReason: { message: "password=fixture" },
  })
  dock.bind("s", "current")
  await tick()
  expect(dock.root.textContent).toContain("<img>")
  dock.root.click()
  const text = sheet()!.querySelector("textarea")!
  expect(text.value).not.toContain("fixture")
  expect(text.readOnly).toBe(true)
  expect(action("保存修改")).toBeUndefined()
  action("清除目标")!.click()
  expect(document.body.outerHTML).not.toContain("fixture")
  expect(document.querySelector("img")).toBeNull()
  expect(rpc).toHaveBeenCalledOnce()
})

it("relabels both the accessible status and actions in every language", async () => {
  vi.mocked(rpc).mockResolvedValue({ ...goal, phase: "paused" })
  dock.bind("s", "current")
  for (const code of Object.keys(languages)) {
    await applyLanguage(code as keyof typeof languages)
    dock.relabel()
    await tick()
    expect(dock.root.getAttribute("aria-label")).toBe(tr("目标操作，{0}，{1}", "First line", tr("已暂停")))
    dock.root.click()
    expect(action(tr("继续"))).toBeDefined()
    expect(action(tr("暂停"))).toBeUndefined()
    sheet()!.close()
  }
})

it("allows a fresh read after interruption, with no replay of a prior write", async () => {
  dock.bind("s", "current")
  await tick()
  dock.root.click()
  vi.mocked(subscribe).mock.calls[0][3]("offline")
  expect(sheet()!.textContent).toContain("offline")
  expect(action("刷新")?.hidden).toBe(false)
  vi.mocked(rpc).mockRejectedValueOnce(new Error("read failed"))
  action("刷新")!.click()
  await tick()
  expect(subscribe).toHaveBeenCalledTimes(2)
  expect(sheet()!.textContent).toContain("read failed")
  expect(action("刷新")?.hidden).toBe(false)
  action("暂停")!.click()
  action("刷新")!.click()
  await tick()
  expect(action("刷新")?.hidden).toBe(true)
  expect(subscribe).toHaveBeenCalledTimes(2)
  expect(vi.mocked(rpc).mock.calls.map(call => call[0])).toEqual(["goals/get", "goals/get", "goals/get"])
})
