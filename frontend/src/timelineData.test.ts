import { expect, it } from "vitest"
import { percent, project, sameTarget } from "./timelineData"
import { chronicle, gaps, related } from "./timelineChronicle"

const task = (id: string, fields: Record<string, unknown> = {}) => ({
  id,
  title: id,
  status: "pending",
  done: [0, 1],
  ...fields,
})
const tree = (tasks: unknown[]) => project({ trees: [{ id: "plan", title: "Plan", tasks }] })!.active!
const report = (id: string, start: number, end: number, fields: Record<string, unknown> = {}) => ({
  id,
  start,
  end,
  level: 0,
  summary: { progress: ["progress", "  ", 1] },
  ...fields,
})
const minute = 60000
const at = (minutes: number) => minutes * minute
const revision = (time: number, previousProgress: number | null, progress: number, note = "") => ({
  at: at(time),
  status: progress === 1 ? "done" : "active",
  previousProgress,
  progress,
  note,
})
const thread = (at: number, id: string) => ({
  id,
  target: { kind: "tree", tree: "plan" },
  text: "Question",
  createdAt: at,
})

it("discards malformed records individually and resolves a stale activeTreeId to the last plan", () => {
  expect(project(null)).toBeUndefined()
  expect(project({})?.active).toBeUndefined()
  const view = project({
    activeTreeId: "gone",
    trees: [null, { id: "plan", title: "Plan", tasks: [task("bad", { done: [1, 0] }), task("t"), null] }],
    reports: [{ id: "missing" }, report("r", 0, minute, { policy: "not JSON" })],
    annotations: [
      thread(1, "a"),
      { ...thread(2, "bad"), target: { kind: "x" } },
      { ...thread(3, "b"), target: { kind: "task", tree: "plan", task: "t" } },
      { ...thread(4, "bad"), reply: { text: "missing stamp" } },
    ],
  })!
  expect(view.active?.tasks.map(t => t.id)).toEqual(["t"])
  expect(view.annotations.map(n => n.id)).toEqual(["a", "b"])
  expect(sameTarget(view.annotations[0].target, view.annotations[1].target)).toBe(false)
  expect(view.reports).toHaveLength(1)
  expect(view.reports[0]).toMatchObject({ progress: ["progress"], worked: minute, window: [0, minute] })
  expect(view.reports[0].period).toBeUndefined()
})

it("measures weighted siblings recursively, identifies active leaves and caps incomplete groups", () => {
  const plan = tree([
    task("done", { status: "done", timeShare: 3 }),
    task("parent", { status: "active", mode: "parallel" }),
    task("half", { parent: "parent", status: "active", done: [1, 2] }),
    task("blocked", { parent: "parent", status: "blocked" }),
    task("removed", { status: "retired", timeShare: 100 }),
  ])
  expect(plan.measure.progress).toBeCloseTo(0.8125)
  expect(plan.measure.parts).toEqual({ done: 0.8125, active: 0.0625, pending: 0, blocked: 0.125 })
  expect(plan.measure.leaves).toEqual({ done: 1, active: 1, pending: 0, blocked: 1 })
  expect(plan.working.map(t => t.id)).toEqual(["half"])
  expect(plan.blocked.map(t => t.id)).toEqual(["blocked"])
  expect(plan.byId.get("parent")?.parallel).toBe(true)
  expect(plan.byId.get("parent")?.share).toBe(0.25)
  expect(percent(tree([task("almost", { status: "active", done: [1, 1] })]).measure.progress)).toBe("99%")
  expect([0, 0.001, 0.999, 1].map(percent)).toEqual(["0%", "1%", "99%", "100%"])
  expect(tree([task("paused", { status: "paused" })]).measure.status).toBe("paused")
})

it("nests rollups, uses turn windows with slack, and groups only uncovered leaf changes", () => {
  const tasks = [
    task("g", { history: [revision(97, 0.67, 0.65)] }),
    task("one", { parent: "g", history: [revision(1, null, 0.25), revision(5, 0.25, 0.5), revision(97, 0.5, 1)] }),
    task("two", { parent: "g", history: [revision(50, 0, 0.5), revision(53, 0.5, 1)] }),
  ]
  const reports = [
    report("quarter", at(85), at(100)),
    report("hour", at(40), at(100), { children: ["quarter"], level: 1 }),
    report("all", 0, at(100), {
      level: 2,
      policy: "[900000,4,4]",
      children: ["hour"],
      ranges: [
        [at(30), at(31)],
        [at(98), at(100)],
      ],
      workMs: 58000,
    }),
    report("quiet", at(100), at(115), { source: "no-activity" }),
  ]
  const view = project({
    trees: [{ id: "plan", title: "Plan", tasks }],
    reports,
    annotations: [{ ...thread(at(11), "n"), reply: { text: "yes", createdAt: at(12) } }],
  })!
  const feed = chronicle(view)
  expect(feed.all.map(r => r.at)).toEqual([at(100), at(53), at(12), at(5)])
  expect(feed.reports).toHaveLength(1)
  expect(feed.milestones).toHaveLength(3)
  expect(feed.discussions[0].at).toBe(at(12))
  expect(gaps(feed.all)).toEqual([at(45), at(38), 0, 0])
  expect(feed.children(view.reports[2]).map(r => r.id)).toEqual(["hour"])
  expect(view.reports[2]).toMatchObject({ worked: 58000, period: at(240), window: [at(98), at(100)] })
  expect(feed.changes(view.reports[2]).map(e => e.task.id)).toEqual(["g", "one"])
  expect(feed.all[1]).toMatchObject({ events: [{ from: 0, to: 1 }] })
  expect(related(view.active!.byId.get("one")!, view.reports).map(r => r.id)).toEqual(["quarter", "hour", "all"])
})

it("falls back to a report period without double-counting and never copies a newer note into an older event", () => {
  const tasks = [task("old", { history: [revision(10, 0, 0.4), revision(95, 0.4, 0.7)], note: "newer" })]
  const view = project({
    trees: [{ id: "plan", title: "Plan", tasks }],
    reports: [
      report("early", 0, at(60), { ranges: [[at(50), at(55)]], source: "no-activity", toolCount: 0 }),
      report("late", at(80), at(100)),
    ],
  })!
  const feed = chronicle(view)
  expect(feed.all).toHaveLength(2)
  expect(feed.changes(view.reports[0])[0].note).toBe("")
  expect(feed.changes(view.reports[1])[0].note).toBe("newer")
})

it("does not mark a gap between notes within one long working stretch", () => {
  const feed = chronicle(
    project({
      reports: [report("session", 0, at(70), { ranges: [[1, at(70)]] })],
      annotations: [thread(at(5), "a"), thread(at(65), "b")],
    })!,
  )
  expect(gaps(feed.all)).toEqual([0, 0, 0])
})
