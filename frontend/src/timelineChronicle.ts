import type { Annotation, Report, Task, View } from "./timelineData"

export interface Change {
  at: number
  tree: string
  task: Task
  status: string
  title: string
  from?: number
  to: number
  note: string
}

type Entry = { at: number; start: number } & (
  { report: Report; events: Change[] } | { note: Annotation } | { events: Change[] }
)

export interface Chronicle {
  all: Entry[]
  reports: Entry[]
  discussions: Entry[]
  milestones: Entry[]
  children: (r: Report) => Report[]
  changes: (r: Report) => Change[]
}

const minute = 60000
const newest = (a: { at: number }, b: { at: number }) => b.at - a.at

function edits(view: View) {
  const all: Change[] = []
  for (const tree of view.trees) {
    for (const task of tree.tasks) {
      for (const r of task.history) {
        all.push({
          tree: tree.id,
          task,
          title: r.title || task.title,
          at: r.at,
          from: r.previousProgress,
          to: r.progress,
          status: r.status,
          note: r.note,
        })
      }
      if (!task.history.length && task.updatedAt > 0) {
        all.push({
          tree: tree.id,
          task,
          title: task.title,
          at: task.updatedAt,
          to: task.status === "done" ? 1 : Math.min(1, task.done / task.total),
          status: task.status,
          note: task.note,
        })
      }
    }
  }
  return all.sort((a, b) => a.at - b.at)
}

function combine(rows: Change[], report = false) {
  const end = new Map<Task, Change>()
  for (const row of rows) {
    const first = end.get(row.task)
    const change = { ...row }
    if (report) {
      change.title = row.task.title
      if (first) change.from = first.from
      if (!row.note && row.at === row.task.history.at(-1)?.at) change.note = row.task.note
    } else if (first) {
      change.from = first.from ?? row.from
      change.note = row.note || first.note
    }
    end.set(row.task, change)
  }
  return [...end.values()].sort(newest)
}

function bursts(edits: Change[]): Entry[] {
  const groups: Change[][] = []
  for (const edit of edits) {
    const group = groups.at(-1)
    if (group && edit.at - group.at(-1)!.at <= 5 * minute) group.push(edit)
    else groups.push([edit])
  }
  return groups.reverse().map(group => ({ start: group[0].at, at: group.at(-1)!.at, events: combine(group) }))
}

export function related(task: Task, reports: Report[]) {
  const times = task.history.map(h => h.at)
  if (task.updatedAt > 0) times.push(task.updatedAt)
  return reports
    .filter(r => !r.quiet && times.some(at => at >= r.start && at <= r.end))
    .sort((a, b) => b.end - a.end || a.level - b.level)
}

export function gaps(entries: Entry[]) {
  let since = Infinity
  return entries.map((entry, i) => {
    since = Math.min(since, entry.start)
    const gap = since - entries[i + 1]?.at
    return gap >= 30 * minute ? gap : 0
  })
}

export function chronicle(view: View): Chronicle {
  const all = edits(view)
  const covered = new Set<Change>()
  function range(from: number, to: number) {
    let lo = 0,
      hi = all.length
    while (lo < hi) {
      const mid = (lo + hi) >>> 1
      if (all[mid].at < from) lo = mid + 1
      else hi = mid
    }
    const rows: Change[] = []
    while (lo < all.length && all[lo].at <= to) rows.push(all[lo++])
    return rows
  }
  // Prefer the latest burst of work. If only the whole period finds edits,
  // the same wider span must also be excluded from standalone milestones.
  function changes(r: Report, mark = false) {
    const [start, end] = r.window
    let rows = r.ranges.length ? range(start - 2 * minute, end + 2 * minute) : []
    if (!rows.length) rows = range(r.start, r.end)
    if (mark) for (const row of rows) covered.add(row)
    return combine(rows, true)
  }
  const worked = view.reports.filter(r => !r.quiet).sort((a, b) => b.end - a.end)
  const byId = new Map(worked.map(r => [r.id, r]))
  const nested = new Set(worked.flatMap(r => r.children.filter(id => id !== r.id)))
  const reports = worked
    .filter(r => !nested.has(r.id))
    .map(report => ({
      report,
      start: report.window[0],
      at: report.window[1],
      events: changes(report, true),
    }))
    .sort(newest)
  const leaves = all.filter(e => !e.task.children.length && (e.task.history.length || e.status !== "pending"))
  const discussions = view.annotations
    .map(note => {
      const at = note.reply?.createdAt ?? note.createdAt
      return { note, at, start: at }
    })
    .sort(newest)
  return {
    all: [...reports, ...bursts(leaves.filter(e => !covered.has(e))), ...discussions].sort(newest),
    reports,
    discussions,
    milestones: bursts(leaves),
    changes,
    children: r =>
      r.children
        .map(id => byId.get(id))
        .filter((child): child is Report => !!child && child.id !== r.id)
        .sort((a, b) => b.end - a.end),
  }
}
