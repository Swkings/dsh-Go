// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import { AutoResume } from "./autoResume"

const { watch, detach, decide, listen } = vi.hoisted(() => ({
  watch: vi.fn(),
  detach: vi.fn(),
  decide: vi.fn(),
  listen: vi.fn(),
}))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({
  WatchAutoResume: watch,
  UnwatchAutoResume: detach,
  DecideAutoResume: decide,
}))
vi.mock("@wailsio/runtime", () => ({ Events: { On: listen } }))

beforeEach(() => {
  watch.mockReset().mockResolvedValue(undefined)
  detach.mockReset().mockResolvedValue(undefined)
  decide.mockReset().mockResolvedValue(undefined)
  listen.mockReset().mockReturnValue(vi.fn())
  document.body.replaceChildren()
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})

const waiting = (sessionId: string) => ({ sessionId, status: "awaiting-decision", title: sessionId })
const report = {
  runId: "run",
  startedAt: 1234,
  items: [{ sessionId: "saved", status: "resumed", errorCode: "SESSION_AUTO_RESUME_UNFLUSHED" }],
}
const state = (revision: string, items: unknown[], earlierRuns: unknown[] = []) => ({
  revision,
  view: { selectionLimit: 1, items, earlierRuns },
})
const boxes = () => Array.from(document.querySelectorAll<HTMLInputElement>("dialog input"))
const find = (selector: string) => document.querySelector<HTMLButtonElement>(selector)!
const details = () => find(".recovery-summary").click()
const quick = () => find(".auto-resume button:last-child")
const emit = (data: unknown, index = 0) => listen.mock.calls[index][1]({ data })

function create() {
  const open = vi.fn(),
    refresh = vi.fn()
  const recovery = new AutoResume(open, refresh)
  document.body.append(recovery.root)
  recovery.reset(true)
  const id = watch.mock.calls[0][0]
  expect(listen.mock.calls[0][0]).toBe("auto-resume:" + id)
  expect(recovery.root.hidden).toBe(true)
  return { recovery, id, open, refresh }
}

it("quick resume respects the host limit without dismissing the rest or claiming success before readback", async () => {
  const { id, refresh, recovery } = create()
  emit(state("one", [waiting("a"), waiting("b")]))
  const first = quick()
  first.click()
  first.click()
  await Promise.resolve()
  expect(decide).toHaveBeenCalledExactlyOnceWith(id, "one", { resume: ["a"], dismiss: [] })
  expect(quick().disabled).toBe(true)
  expect(recovery.root.textContent).toContain("待恢复任务 · 2")
  expect(refresh).not.toHaveBeenCalled()
  emit(state("two", [{ sessionId: "a", status: "resumed" }, waiting("b")]))
  expect(refresh).toHaveBeenCalledOnce()
  expect(quick().disabled).toBe(false)
  expect(recovery.root.textContent).toContain("待恢复任务 · 1")
})

it("keeps only still-pending selections and makes unselected dismissals explicit", () => {
  const { id } = create()
  emit(state("first", [waiting("a"), waiting("b")]))
  details()
  expect(boxes()[0].checked).toBe(true)
  expect(boxes()[1].disabled).toBe(true)
  boxes()[0].click()
  boxes()[1].click()
  const previous = find("dialog button.primary")
  emit(state("second", [waiting("c"), waiting("b"), { sessionId: "a", status: "queued" }]))
  previous.click()
  expect(decide).not.toHaveBeenCalled()
  expect(boxes().map(i => i.checked)).toEqual([false, true])
  expect(document.body.textContent).toContain("其余待恢复任务将被放弃")
  find("dialog button.primary").click()
  expect(decide).toHaveBeenCalledExactlyOnceWith(id, "second", { resume: ["b"], dismiss: ["c"] })
})

it("dismisses only pending work and clears completed sessions and previous reports separately", async () => {
  const { id, recovery, open } = create()
  const settled = { sessionId: "failed", status: "failed", title: "token=redacted-value", error: "private" }
  emit(state("one", [waiting("a"), waiting("b"), settled], [report]))
  details()
  expect(document.body.textContent).not.toMatch(/redacted-value|private/)
  expect(document.body.textContent).toContain("尚未确认保存")
  find("dialog button.danger").click()
  expect(decide).toHaveBeenCalledExactlyOnceWith(id, "one", { resume: [], dismiss: ["a", "b"] })
  await Promise.resolve()
  emit(state("two", [settled, { sessionId: "other", status: "resuming" }], [report]))
  expect(find("dialog .actions button").disabled).toBe(true)
  emit(state("three", [settled, { sessionId: "other", status: "unknown" }], [report]))
  recovery.relabel()
  expect(document.body.textContent).toContain("未知状态")
  find(".recovery-list button").click()
  expect(open).toHaveBeenCalledExactlyOnceWith("saved")
  quick().click()
  expect(decide).toHaveBeenLastCalledWith(id, "three", { resume: [], dismiss: ["failed"], acknowledge: ["run"] })
  emit(state("four", []))
  expect(recovery.root.hidden).toBe(true)
})

it("does not replay a lost acknowledgement, including after reconnect and explicit refresh", async () => {
  decide.mockRejectedValueOnce(new Error("auto-resume/unconfirmed"))
  const { recovery } = create()
  emit(state("first", [waiting("a")]))
  quick().click()
  emit({ view: null })
  emit(state("second", [waiting("a")]))
  await vi.waitFor(() => expect(recovery.root.textContent).toContain("勿重复提交"))
  expect(quick().disabled).toBe(true)
  find(".auto-resume .problem").click()
  emit(state("third", [waiting("a")]), 1)
  expect(quick().disabled).toBe(false)
  expect(decide).toHaveBeenCalledOnce()
})

it("discards stale host events, controls and delayed replies across connection changes", async () => {
  let reject!: (reason: Error) => void
  decide.mockImplementationOnce(
    () =>
      new Promise((_, fail) => {
        reject = fail
      }),
  )
  let start!: () => void
  watch.mockImplementationOnce(
    () =>
      new Promise<void>(resolve => {
        start = resolve
      }),
  )
  const { recovery, id } = create()
  emit(state("old", [waiting("a")]))
  details()
  const old = find("dialog button.primary")
  old.click()
  recovery.reset(true)
  expect(document.querySelector("dialog")).toBeNull()
  expect(detach).not.toHaveBeenCalled()
  start()
  reject(new Error("auto-resume/unconfirmed"))
  emit(state("stale", [waiting("a")]))
  expect(recovery.root.hidden).toBe(true)
  emit(state("new", [waiting("a")]), 1)
  old.click()
  await vi.waitFor(() => expect(detach).toHaveBeenCalledExactlyOnceWith(id))
  expect(decide).toHaveBeenCalledOnce()
  expect(quick().disabled).toBe(false)
  expect(document.body.textContent).not.toContain("勿重复提交")
  recovery.reset(false)
  expect(recovery.root.hidden).toBe(true)
})

it("hides missing plugin and empty reports while keeping read failures visible", () => {
  const { recovery } = create()
  emit(state("no-items", [], [{ ...report, items: [] }]))
  expect(recovery.root.hidden).toBe(true)
  emit({ done: true, error: false })
  expect(recovery.root.hidden).toBe(true)
  recovery.reset(true)
  emit({ done: true, error: true }, 1)
  expect(recovery.root.textContent).toContain("无法读取恢复状态")
})
