import { tr, translatedLabels } from "./i18n"

export type Target =
  | { kind: "tree"; tree: string }
  | { kind: "task"; tree: string; task: string }
  | { kind: "report"; report: string }

export interface Annotation {
  id: string
  target: Target
  text: string
  createdAt: number
  reply?: { text: string; createdAt: number }
  control?: { action: string; delivery: string; outcome?: { status: string; at: number } }
}

export interface Revision {
  at: number
  progress: number
  previousProgress?: number
  status: string
  title: string
  note: string
  details: string
  priority: string
}

export const segments = ["done", "active", "pending", "blocked"] as const
type Segment = (typeof segments)[number]
type Parts = Record<Segment, number>

export interface Measure {
  progress: number
  status: string
  parts: Parts
  leaves: Parts
}

interface Item {
  id: string
  title: string
  description: string
  createdAt: number
  updatedAt: number
  children: Task[]
  measure: Measure
}

export interface Task extends Item {
  parent?: string
  done: number
  total: number
  weight: number
  share: number
  priority: string
  status: string
  note: string
  details: string
  parallel: boolean
  history: Revision[]
}

export interface Tree extends Item {
  tasks: Task[]
  byId: Map<string, Task>
  working: Task[]
  blocked: Task[]
}

export interface Report {
  id: string
  level: number
  start: number
  end: number
  window: [number, number]
  ranges: [number, number][]
  period?: number
  worked: number
  toolCount: number
  progress: string[]
  uncertainties: string[]
  userActions: string[]
  children: string[]
  quiet: boolean
}

export interface View {
  trees: Tree[]
  active?: Tree
  reports: Report[]
  annotations: Annotation[]
  error: string
}

export const labels = translatedLabels({
  done: "已完成",
  active: "进行中",
  pending: "待开始",
  paused: "已暂停",
  blocked: "受阻",
})
export function statusLabel(value: string) {
  return labels[value] ?? tr("待开始")
}

export function percent(progress: number) {
  if (progress <= 0) return "0%"
  return (progress >= 1 ? 100 : Math.min(99, Math.max(1, Math.floor(progress * 100)))) + "%"
}

const object = (v: unknown): v is Record<string, any> => !!v && typeof v === "object" && !Array.isArray(v)
const list = (v: unknown): unknown[] => (Array.isArray(v) ? v : [])
const str = (v: unknown) => typeof v === "string"
const text = (v: unknown) => (str(v) ? v : "")
const number = (v: unknown): v is number => typeof v === "number" && Number.isFinite(v)
const stamp = (v: unknown) => (number(v) ? Math.round(v) : 0)
const fraction = (v: number) => Math.min(1, Math.max(0, v))

function annotation(v: unknown): Annotation[] {
  if (!object(v) || !str(v.id) || !str(v.text) || !number(v.createdAt) || !object(v.target)) return []
  const { target: t, reply, control } = v
  if (
    t.kind === "tree"
      ? !str(t.tree)
      : t.kind === "task"
        ? !str(t.tree) || !str(t.task)
        : t.kind !== "report" || !str(t.report)
  )
    return []
  if (reply != null && (!str(reply.text) || !number(reply.createdAt))) return []
  if (control != null) {
    const { action, delivery, outcome } = control
    if (!str(action) || !str(delivery) || (outcome != null && (!str(outcome.status) || !number(outcome.at))))
      return []
  }
  return [v as Annotation]
}

function revision(v: unknown): Revision[] {
  if (!object(v) || !number(v.at) || v.at <= 0) return []
  return [
    {
      at: stamp(v.at),
      progress: number(v.progress) ? fraction(v.progress) : 0,
      previousProgress: number(v.previousProgress) ? fraction(v.previousProgress) : undefined,
      status: text(v.status) || "pending",
      title: text(v.title),
      note: text(v.note),
      details: text(v.details),
      priority: text(v.priority),
    },
  ]
}

const empty = (): Parts => ({ done: 0, active: 0, pending: 0, blocked: 0 })
const remainder = (status: string): Segment => (status === "active" || status === "blocked" ? status : "pending")

function leaf(status: string, done: number, total: number): Measure {
  const progress = status === "done" ? 1 : fraction(done / total)
  const parts = empty(),
    leaves = empty()
  parts.done = progress
  parts[remainder(status)] = 1 - progress
  leaves[status === "done" ? "done" : remainder(status)] = 1
  return { progress, status, parts, leaves }
}

// Each group consumes exactly its share among siblings, regardless of the
// number of descendants. An unfinished group must not round up to 100%.
function measure(group: Item) {
  const rows = group.children
  if (!rows.length) return
  const largest = rows.reduce((m, t) => Math.max(m, t.weight), 0)
  const total = rows.reduce((n, t) => n + t.weight / largest, 0)
  const states = new Set<string>()
  const leaves = empty(),
    parts = empty()
  for (const task of rows) {
    measure(task)
    states.add(task.measure.status)
    task.share = task.weight / largest / total
    for (const key of segments) {
      parts[key] += task.share * task.measure.parts[key]
      leaves[key] += task.measure.leaves[key]
    }
  }
  const status =
    states.size === 1 && states.has("done")
      ? "done"
      : (["active", "blocked", "paused"].find(k => states.has(k)) ?? "pending")
  const progress = status === "done" ? 1 : Math.min(0.9999, parts.done)
  parts.done = progress
  const rest = parts.active + parts.pending + parts.blocked
  if (rest === 0) parts[remainder(status)] = 1 - progress
  else
    for (const key of ["active", "pending", "blocked"] as const) parts[key] = (parts[key] / rest) * (1 - progress)
  group.measure = { progress, status, parts, leaves }
}

function tree(v: unknown): Tree[] {
  if (!object(v) || !str(v.id) || !str(v.title)) return []
  const tasks: Task[] = [],
    byId = new Map<string, Task>()
  const result: Tree = {
    id: v.id,
    title: v.title,
    description: text(v.description),
    createdAt: stamp(v.createdAt),
    updatedAt: 0,
    tasks,
    byId,
    working: [],
    blocked: [],
    children: [],
    measure: { progress: 0, status: "pending", parts: empty(), leaves: empty() },
  }
  for (const t of list(v.tasks)) {
    if (
      !object(t) ||
      !str(t.id) ||
      !str(t.title) ||
      !str(t.status) ||
      !Array.isArray(t.done) ||
      t.done.length !== 2
    )
      continue
    const [done, total] = t.done
    if (!number(done) || !number(total) || total <= 0 || byId.has(t.id)) continue
    result.updatedAt = Math.max(result.updatedAt, stamp(t.updatedAt))
    if (t.status === "retired") continue
    const task: Task = {
      id: t.id,
      title: t.title,
      description: text(t.description),
      parent: str(t.parent) ? t.parent : undefined,
      done,
      total,
      status: t.status,
      share: 0,
      weight: number(t.timeShare) && t.timeShare > 0 ? t.timeShare : 1,
      note: text(t.note),
      details: text(t.details),
      priority: text(t.priority),
      parallel: t.mode === "parallel",
      createdAt: stamp(t.createdAt),
      updatedAt: stamp(t.updatedAt),
      history: list(t.history).flatMap(revision),
      children: [],
      measure: leaf(t.status, done, total),
    }
    tasks.push(task)
    byId.set(t.id, task)
  }
  for (const task of tasks) {
    if (task.parent === undefined) result.children.push(task)
    else byId.get(task.parent)?.children.push(task)
  }
  measure(result)
  result.working = tasks.filter(t => !t.children.length && t.status === "active")
  result.blocked = tasks.filter(t => !t.children.length && t.status === "blocked")
  return [result]
}

function cadence(policy: unknown, level: number) {
  if (!str(policy)) return
  let parts
  try {
    parts = JSON.parse(policy)
  } catch {
    return
  }
  if (!Array.isArray(parts) || level < 0 || parts.length <= level) return
  let ms = 1
  for (const n of parts.slice(0, level + 1)) {
    if (!number(n) || n <= 0) return
    ms = Math.round(ms * n)
  }
  if (number(ms)) return ms
}

function report(v: unknown): Report[] {
  if (!object(v) || !str(v.id) || !number(v.level) || !number(v.start) || !number(v.end) || !object(v.summary))
    return []
  const start = stamp(v.start),
    end = stamp(v.end),
    level = stamp(v.level)
  const ranges: [number, number][] = []
  let window: [number, number] = [start, end]
  for (const pair of list(v.ranges)) {
    if (!Array.isArray(pair) || pair.length !== 2 || !number(pair[0]) || !number(pair[1]) || pair[1] <= pair[0])
      continue
    const range: [number, number] = [stamp(pair[0]), stamp(pair[1])]
    if (!ranges.length || range[1] > window[1]) window = range
    ranges.push(range)
  }
  const lines = (key: string) =>
    list(v.summary[key])
      .filter(str)
      .filter(s => s.trim())
  return [
    {
      id: v.id,
      level,
      start,
      end,
      window,
      ranges,
      period: cadence(v.policy, level),
      toolCount: stamp(v.toolCount),
      worked: number(v.workMs) ? stamp(v.workMs) : Math.max(0, window[1] - window[0]),
      quiet: v.source === "no-activity" && stamp(v.workMs) <= 0 && !ranges.length,
      children: list(v.children).filter(str),
      progress: lines("progress"),
      uncertainties: lines("uncertainties"),
      userActions: lines("userActions"),
    },
  ]
}

export function project(value: unknown): View | undefined {
  if (!object(value)) return
  const trees = list(value.trees).flatMap(tree)
  return {
    trees,
    active: trees.find(t => t.id === value.activeTreeId) ?? trees.at(-1),
    reports: list(value.reports).flatMap(report),
    annotations: list(value.annotations).flatMap(annotation),
    error: text(value.error),
  }
}

export function sameTarget(a: Target, b: Target) {
  if (a.kind === "report") return b.kind === "report" && a.report === b.report
  return a.kind === b.kind && a.tree === b.tree && (a.kind === "tree" || (b.kind === "task" && a.task === b.task))
}
