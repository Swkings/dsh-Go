import { ArrowLeft, ChevronDown, ChevronRight, MessageSquare, Pause, Play, Trash2, Upload } from "lucide"
import { tr, locale, translatedLabels } from "./i18n"
import { maskSecrets } from "./privacy"
import { button, el, iconButton } from "./ui"
import { chronicle, gaps, related, type Change, type Chronicle } from "./timelineChronicle"
import { subject } from "./timelineActions"
import {
  labels,
  percent,
  sameTarget,
  segments,
  statusLabel,
  type Annotation,
  type Measure,
  type Report,
  type Target,
  type Task,
  type Tree,
  type View,
} from "./timelineData"

export type Action = "import" | "remove" | "pause" | "resume" | "annotate" | "priority"
const filters = translatedLabels({ all: "全部", reports: "周期报告", milestones: "任务演进", discussions: "讨论" })
type Filter = "all" | "reports" | "milestones" | "discussions"
const receipts = translatedLabels({
  applied: "已处理",
  completed: "已完成",
  answered: "已回复",
  unavailable: "没法处理",
  superseded: "已被新请求替代",
  sending: "发送中",
  unknown: "可能没送达",
})

export function action(label: string, fn: () => void, style = "", symbol?: Parameters<typeof button>[1]) {
  const b = button(label, symbol, style)
  b.onclick = () => {
    if (b.isConnected && b.closest("dialog[open]")) fn()
  }
  return b
}
export function line(...children: HTMLElement[]) {
  const node = el("div", "timeline-line")
  node.append(...children)
  return node
}
export function stamp(at: number) {
  return new Date(at).toLocaleString(locale(), { dateStyle: "medium", timeStyle: "short" })
}
function span(ms: number) {
  const unit = ms >= 3600000 ? "hour" : ms >= 60000 ? "minute" : "second"
  const scale = unit === "hour" ? 3600000 : unit === "minute" ? 60000 : 1000
  return new Intl.NumberFormat(locale(), {
    style: "unit",
    unit,
    unitDisplay: "short",
    maximumFractionDigits: 1,
  }).format(ms / scale)
}
export function range(r: Report) {
  return stamp(r.window[0]) + " – " + stamp(r.window[1])
}
function block(title: string, ...children: HTMLElement[]) {
  const box = el("section", "timeline-block")
  box.append(el("h3", "", title), ...children)
  return box
}
function copy(value: string) {
  return el("p", "timeline-copy", maskSecrets(value))
}
function list(title: string, items: string[]) {
  if (!items.length) return []
  const itemsList = el("ul")
  for (const text of items) itemsList.append(el("li", "", maskSecrets(text)))
  return [block(title, itemsList)]
}
export function status(status: string) {
  const mark = el("span", "timeline-tag", statusLabel(status))
  mark.dataset.status = status
  return mark
}
export function progress(m: Measure) {
  const bar = el("div", "timeline-bar")
  bar.setAttribute("role", "progressbar")
  bar.setAttribute("aria-label", tr("进度"))
  bar.setAttribute("aria-valuenow", percent(m.progress).slice(0, -1))
  for (const key of segments) {
    const part = el("span")
    part.dataset.status = key
    part.style.width = m.parts[key] * 100 + "%"
    bar.append(part)
  }
  return bar
}

function thread(note: Annotation) {
  const author = line(el("strong", "", tr("你")), el("small", "", stamp(note.createdAt)))
  const node = el("article", "timeline-thread")
  if (note.control) {
    const c = note.control
    const text = receipts[c.outcome?.status ?? ""] ?? receipts[c.delivery] ?? tr("等 DSH 处理")
    const label = (c.action === "pause" ? tr("暂停") : tr("继续")) + " · " + text
    author.append(el("small", "timeline-tag", label))
  } else if (!note.reply) author.append(el("small", "", tr("等 DSH 回复")))
  node.append(author, copy(note.text))
  if (note.reply) node.append(el("small", "", "DSH · " + stamp(note.reply.createdAt)), copy(note.reply.text))
  return node
}

function taskTarget(tree: Tree, task: Task): Target {
  return { kind: "task", tree: tree.id, task: task.id }
}
function reportTarget(report: Report): Target {
  return { kind: "report", report: report.id }
}

export class Pages {
  readonly root = el("div", "timeline-content")
  private view!: View
  private feed!: Chronicle
  private editable = false
  private running = false
  private plan = ""
  private history: { target: Target; scroll: number }[] = []
  private limits = new Map<string, number>()
  private folded = new Map<string, boolean>()
  private tab: "tasks" | "feed" = "tasks"
  private filter: Filter = "all"

  constructor(private edit: (action: Action, target?: Target) => void) {}

  update(view: View, editable: boolean, running: boolean) {
    if (!this.view && !view.active && (view.reports.length || view.error || view.annotations.length))
      this.tab = "feed"
    if (this.view !== view) this.feed = chronicle(view)
    this.view = view
    this.editable = editable
    this.running = running
    this.draw()
  }

  select(id: string) {
    this.plan = id
    this.history = []
    this.tab = "tasks"
    this.draw(0)
  }

  private goto(target: Target) {
    this.history.push({ target, scroll: this.root.scrollTop })
    this.draw(0)
  }

  // Restore each list's visible range on live updates and back navigation.
  private batch<T>(name: string, values: T[], render: (item: T, index: number) => HTMLElement, size = 50) {
    const list = el("div", "timeline-list")
    const page = this.history.at(-1)?.target ?? (this.plan || this.view.active?.id)
    const key = JSON.stringify([this.tab, this.filter, page, name])
    let index = 0
    const more = (limit: number) => {
      const end = Math.min(values.length, limit)
      while (index < end) list.append(render(values[index], index++))
      const left = values.length - index
      if (!left) return
      const next = action(left > size ? tr("加载更多") : tr("展开其余 {0} 项", left), () => {
        next.remove()
        this.limits.set(key, limit + size)
        more(limit + size)
      })
      list.append(next)
    }
    more(this.limits.get(key) ?? size)
    return list
  }

  private draw(scroll = this.root.scrollTop) {
    const page = this.history.at(-1)
    const content = this.root
    content.replaceChildren()
    if (page) {
      const back = action(
        tr("返回"),
        () => {
          this.history.pop()
          this.draw(page.scroll)
        },
        "",
        ArrowLeft,
      )
      content.append(line(back))
      const item = subject(this.view, page.target)
      if (!item) content.append(copy(tr("这一项已不在时间线里")))
      else if ("report" in item) this.report(item.report)
      else if (item.task) this.task(item.tree, item.task)
      else this.planPage(item.tree)
    } else {
      const plan = this.view.trees.find(t => t.id === this.plan) ?? this.view.active
      const tabs = line()
      for (const key of ["tasks", "feed"] as const) {
        const b = action(key === "tasks" ? tr("任务") : tr("时间脉络"), () => {
          this.tab = key
          this.draw(0)
        })
        b.setAttribute("aria-pressed", String(this.tab === key))
        tabs.append(b)
      }
      content.append(tabs)
      if (this.tab === "feed") this.chroniclePage()
      else {
        const tools = line()
        if (this.view.trees.length > 1) {
          const picker = el("select")
          picker.setAttribute("aria-label", tr("计划"))
          for (const tree of this.view.trees) picker.add(new Option(maskSecrets(tree.title), tree.id))
          picker.value = plan!.id
          picker.onchange = () => this.select(picker.value)
          tools.append(picker)
        }
        if (this.editable) {
          const add = action(tr("导入任务树"), () => this.edit("import"), "", Upload)
          add.disabled = this.running
          tools.append(add)
          if (plan) {
            const remove = action(
              tr("删除任务树"),
              () => this.edit("remove", { kind: "tree", tree: plan.id }),
              "danger",
              Trash2,
            )
            remove.disabled = this.running
            tools.append(remove)
          }
        }
        if (tools.childElementCount) content.append(tools)
        if (this.editable && this.running)
          content.append(el("small", "", tr("请先等当前回合结束，再导入或删除任务树。")))
        if (plan) this.planPage(plan)
        else content.append(copy(tr("还没有任务树")))
      }
    }
    content.scrollTop = scroll
  }

  private controls(target: Target, measure?: Measure, task?: Task) {
    if (!this.editable) return
    const buttons = line()
    if (measure && measure.status !== "done") {
      const resume = measure.status === "paused"
      const label = task ? (resume ? tr("继续") : tr("暂停")) : resume ? tr("继续整个计划") : tr("暂停整个计划")
      buttons.append(
        action(label, () => this.edit(resume ? "resume" : "pause", target), "", resume ? Play : Pause),
      )
    }
    buttons.append(action(tr("留言"), () => this.edit("annotate", target), "", MessageSquare))
    if (task) buttons.append(action(tr("优先级"), () => this.edit("priority", target)))
    this.root.append(buttons)
  }

  private notes(target: Target) {
    const rows = this.view.annotations.filter(n => sameTarget(target, n.target))
    if (rows.length)
      this.root.append(block(tr("全部 {0} 条讨论", rows.length), this.batch("notes", rows, thread, 5)))
  }

  private taskLink(tree: Tree, t: Task) {
    const b = action("", () => this.goto(taskTarget(tree, t)), "timeline-task")
    b.append(el("strong", "", maskSecrets(t.title)))
    if (t.priority) b.append(el("small", "", maskSecrets(t.priority)))
    b.append(status(t.measure.status), el("span", "", percent(t.measure.progress)))
    if (t.measure.status === "blocked" && t.note) b.append(el("small", "", tr("受阻：{0}", maskSecrets(t.note))))
    return b
  }

  private planPage(tree: Tree) {
    const target: Target = { kind: "tree", tree: tree.id }
    const m = tree.measure
    const head = block(
      maskSecrets(tree.title),
      line(status(m.status), el("strong", "", percent(m.progress))),
      progress(m),
      line(...segments.map(s => el("small", "", labels[s] + " " + m.leaves[s]))),
    )
    if (tree.description) head.append(copy(tree.description))
    if (tree.updatedAt) head.append(el("small", "", tr("更新于") + " " + stamp(tree.updatedAt)))
    this.root.append(head)
    this.controls(target, m)
    const overview = el("div", "timeline-summary")
    const links = (t: Task) => this.taskLink(tree, t)
    if (tree.working.length) overview.append(block(tr("正在做"), this.batch("working", tree.working, links, 3)))
    if (tree.blocked.length) overview.append(block(tr("受阻"), this.batch("blocked", tree.blocked, links, 3)))
    const latest = this.view.reports.filter(r => !r.quiet).sort((a, b) => b.end - a.end)[0]
    if (latest) overview.append(...list(tr("待你处理"), latest.userActions))
    if (overview.childElementCount) this.root.append(overview)
    this.notes(target)
    const rows: { task: Task; depth: number; key: string; folded: boolean }[] = []
    const walk = (items: Task[], depth: number) => {
      for (const task of items) {
        const key = JSON.stringify([tree.id, task.id])
        const folded = this.folded.get(key) ?? task.measure.status === "done"
        rows.push({ task, depth, key, folded })
        if (!folded && task.children.length) walk(task.children, depth + 1)
      }
    }
    walk(tree.children, 0)
    const treeRows = this.batch("tree", rows, ({ task, depth, key, folded }) => {
      const entry = line()
      entry.classList.add("timeline-row")
      entry.style.marginInlineStart = Math.min(depth * 16, 84) + "px"
      if (task.children.length) {
        const expand = iconButton(maskSecrets(task.title), folded ? ChevronRight : ChevronDown)
        expand.setAttribute("aria-expanded", String(!folded))
        expand.onclick = () => {
          this.folded.set(key, !folded)
          this.draw()
        }
        entry.append(expand)
      }
      entry.append(links(task))
      return entry
    })
    this.root.append(block(tr("任务"), treeRows))
  }

  private task(tree: Tree, task: Task) {
    const path = line(action(maskSecrets(tree.title), () => this.goto({ kind: "tree", tree: tree.id })))
    const seen = new Set([task.id])
    let parent = task.parent
    const parents: Task[] = []
    while (parent && !seen.has(parent)) {
      const item = tree.byId.get(parent)
      if (!item) break
      parents.unshift(item)
      seen.add(parent)
      parent = item.parent
    }
    for (const p of parents) path.append(action(maskSecrets(p.title), () => this.goto(taskTarget(tree, p))))
    this.root.append(path)
    const m = task.measure
    const total = segments.reduce((n, s) => n + m.leaves[s], 0)
    const units = task.children.length
      ? m.leaves.done + " / " + total
      : (m.status === "done" ? task.total : task.done) + " / " + task.total
    const facts = [
      tr("完成量") + " " + units,
      tr("权重") + " " + task.weight,
      tr("占上一级 {0}", Math.round(task.share * 100) + "%"),
    ]
    if (task.children.length) facts.push(task.parallel ? tr("同时进行") : tr("依次进行"))
    if (task.priority) facts.push(maskSecrets(task.priority))
    if (task.createdAt) facts.push(tr("创建于") + " " + stamp(task.createdAt))
    if (task.updatedAt) facts.push(tr("更新于") + " " + stamp(task.updatedAt))
    this.root.append(
      block(
        maskSecrets(task.title),
        line(status(m.status), el("strong", "", percent(m.progress))),
        progress(m),
        line(...facts.map(text => el("small", "", text))),
      ),
    )
    const target = taskTarget(tree, task)
    this.controls(target, m, task)
    for (const [title, text] of [
      [tr("最新备注"), task.note],
      [tr("说明"), task.description],
      [tr("详细记录"), task.details],
    ])
      if (text) this.root.append(block(title, copy(text)))
    if (task.children.length)
      this.root.append(
        block(
          tr("子任务"),
          this.batch("tasks", task.children, t => this.taskLink(tree, t)),
        ),
      )
    if (task.history.length) {
      this.root.append(
        block(
          tr("演进记录"),
          this.batch(
            "history",
            [...task.history].reverse(),
            r => {
              const node = el("article", "timeline-thread")
              const delta =
                (r.previousProgress != null ? percent(r.previousProgress) + " → " : "") + percent(r.progress)
              node.append(line(status(r.status), el("span", "", delta), el("small", "", stamp(r.at))))
              if (r.title && r.title !== task.title) node.append(copy(tr("当时叫「{0}」", r.title)))
              for (const value of [r.note, r.details, r.priority]) if (value) node.append(copy(value))
              return node
            },
            6,
          ),
        ),
      )
    }
    const reports = related(task, this.view.reports)
    if (reports.length)
      this.root.append(
        block(
          tr("相关报告"),
          this.batch("reports", reports, r => this.reportLink(r)),
        ),
      )
    this.notes(target)
  }

  private changes(events: Change[]) {
    return this.batch(
      "events-" + events[0].at,
      events,
      e => {
        const b = action("", () => this.goto({ kind: "task", tree: e.tree, task: e.task.id }), "timeline-task")
        const moved = e.from != null && Math.round(e.from * 100) !== Math.round(e.to * 100)
        b.append(
          el("strong", "", maskSecrets(e.title)),
          status(e.status),
          el("span", "", (moved ? percent(e.from!) + " → " : "") + percent(e.to)),
        )
        if (e.note) b.append(el("small", "", maskSecrets(e.note)))
        return b
      },
      3,
    )
  }

  private reportLink(r: Report) {
    const title = (r.period ? span(r.period) + " · " : "") + range(r)
    return action(title, () => this.goto(reportTarget(r)), "timeline-report")
  }

  private report(report: Report) {
    const facts = [tr("工作时长") + " " + span(report.worked), tr("工具调用") + " " + report.toolCount]
    if (report.period) facts.push(tr("周期") + " " + span(report.period))
    const head = block(tr("报告") + " · " + range(report), line(...facts.map(value => el("small", "", value))))
    if (report.ranges.length) {
      head.append(copy(tr("覆盖时段") + " " + stamp(report.start) + " – " + stamp(report.end)))
      const details = el("details")
      details.append(
        el("summary", "", tr("活跃时段")),
        this.batch("ranges", report.ranges, ([start, end]) => copy(stamp(start) + " – " + stamp(end))),
      )
      head.append(details)
    }
    this.root.append(head)
    this.controls(reportTarget(report))
    this.root.append(
      ...list(tr("需要你做的"), report.userActions),
      ...list(tr("还不确定的"), report.uncertainties),
      ...list(tr("进展"), report.progress),
    )
    const events = this.feed.changes(report)
    if (events.length) this.root.append(block(tr("这段时间推进的任务"), this.changes(events)))
    const children = this.feed.children(report)
    if (children.length)
      this.root.append(
        block(
          tr("下级汇总"),
          this.batch("children", children, r => this.reportLink(r)),
        ),
      )
    this.notes(reportTarget(report))
  }

  private chroniclePage() {
    if (this.view.error)
      this.root.append(el("p", "problem", tr("最近一份报告没写成：{0}", maskSecrets(this.view.error))))
    const tools = line()
    for (const key of ["all", "reports", "milestones", "discussions"] as const) {
      const b = action(filters[key] + " " + this.feed[key].length, () => {
        this.filter = key
        this.draw(0)
      })
      b.setAttribute("aria-pressed", String(this.filter === key))
      tools.append(b)
    }
    this.root.append(tools)
    const rows = this.feed[this.filter]
    if (!rows.length) this.root.append(copy(tr("这里还没有记录")))
    const pauses = gaps(rows)
    this.root.append(
      this.batch(
        "feed",
        rows,
        (entry, index) => {
          const node = el("article", "timeline-entry")
          node.append(el("small", "", stamp(entry.at)))
          if ("note" in entry) {
            const target = entry.note.target
            const item = subject(this.view, target)
            const label = !item
              ? tr("这一项已不在时间线里")
              : "report" in item
                ? range(item.report)
                : maskSecrets(item.task?.title ?? item.tree.title)
            const link = action(label, () => this.goto(target))
            link.disabled = !item
            node.append(line(el("strong", "", tr("讨论")), link), thread(entry.note))
          } else if ("report" in entry) {
            const r = entry.report
            const summary = block(
              tr("周期报告"),
              this.reportLink(r),
              el("small", "", tr("工作时长") + " " + span(r.worked) + " · " + tr("工具调用") + " " + r.toolCount),
            )
            if (r.progress.length) summary.append(copy(r.progress[0]))
            if (r.userActions.length) summary.append(copy(tr("待你处理") + " · " + r.userActions[0]))
            if (r.uncertainties.length) summary.append(copy(tr("待定事项") + " · " + r.uncertainties[0]))
            if (entry.events.length) summary.append(this.changes(entry.events))
            const notes = this.view.annotations.filter(n => n.target.kind === "report" && n.target.report === r.id)
            if (notes.length)
              summary.append(action(tr("全部 {0} 条讨论", notes.length), () => this.goto(reportTarget(r))))
            node.append(summary)
          } else node.append(block(tr("任务演进") + " · " + entry.events.length, this.changes(entry.events)))
          if (pauses[index]) node.append(el("small", "timeline-gap", tr("休止 {0}", span(pauses[index]))))
          return node
        },
        20,
      ),
    )
  }
}
