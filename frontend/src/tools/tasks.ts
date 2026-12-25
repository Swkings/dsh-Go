import { tr } from "../i18n"
import { ListChecks } from "lucide"
import { rpc, subscribe } from "../api"
import type { Tool } from "../shell"
import { el, errorText, modal, notify } from "../ui"
import { action, card, confirmAction, row, sessionSelect } from "./common"
import { type GoalDraft, watchGoal } from "./taskGoal"
import "./tasks.css"

export { schedules } from "./schedules"

interface Job {
  id: string
  label: string
  status: "running" | "stopping" | "completed" | "killed" | "failed"
  progress?: string
  detail?: string
  output?: { total: number }
}

type Frame =
  | { type: "opened" | "status"; job: Job }
  | { type: "output"; chunks: { text: string; gapBefore?: boolean; channel?: string }[]; lossy?: boolean }

const statuses = {
  get running() {
    return tr("运行中")
  },
  get stopping() {
    return tr("正在停止")
  },
  get completed() {
    return tr("已完成")
  },
  get killed() {
    return tr("已终止")
  },
  get failed() {
    return tr("失败")
  },
}

function showOutput(sessionId: string, job: Job) {
  const dialog = modal(tr("作业输出"))
  const summary = el("p", "muted", job.label)
  const state = el("p", "", statuses[job.status])
  const log = el("pre", "task-output")
  dialog.append(summary, state, log)
  const off = subscribe<Frame>(
    "job/follow",
    { request: { sessionId, jobId: job.id } },
    frame => {
      if (frame.type !== "output") {
        state.textContent = [statuses[frame.job.status], frame.job.detail].filter(Boolean).join(" · ")
        return
      }
      const follow = log.scrollHeight - log.scrollTop - log.clientHeight < 20
      if (frame.lossy) log.append(el("span", "muted", tr("部分输出已超出主机保留范围\n")))
      for (const chunk of frame.chunks) {
        if (chunk.gapBefore) log.append("\n…\n")
        log.append(el("span", chunk.channel === "stderr" ? "problem" : "", chunk.text))
      }
      if (follow) log.scrollTop = log.scrollHeight
    },
    message => {
      state.textContent = message
    },
  )
  dialog.addEventListener("close", off, { once: true })
  dialog.showModal()
  return dialog
}

function jobsFor(sessionId: string, list: HTMLElement) {
  let output: HTMLDialogElement | undefined
  const off = subscribe<{ jobs: Job[] }>(
    "job/list",
    { request: { sessionId } },
    ({ jobs }) => {
      list.replaceChildren()
      if (!jobs.length) list.append(el("p", "muted", tr("这个会话还没有后台作业")))
      for (const job of jobs) {
        const item = card(
          job.label,
          [statuses[job.status], job.progress, job.detail, job.output && tr("{0} 字节", job.output.total)]
            .filter(Boolean)
            .join(" · "),
        )
        const buttons = row(
          action(tr("查看输出"), () => {
            output = showOutput(sessionId, job)
          }),
        )
        if (job.status === "running") {
          buttons.append(
            action(
              tr("停止作业"),
              () =>
                confirmAction(tr("停止作业？"), job.label, async () => {
                  const result = await rpc("job/kill", { request: { sessionId, jobId: job.id } })
                  if (result.outcome === "requested") notify(tr("已请求停止，等待主机确认"))
                  else if (result.outcome === "already-finished") notify(tr("作业已结束"))
                  else throw new Error(tr("主机未确认停止请求"))
                }),
              "danger",
            ),
          )
        }
        item.append(buttons)
        list.append(item)
      }
    },
    message => list.replaceChildren(el("p", "problem", message)),
  )
  return () => {
    off()
    output?.close()
  }
}

export const tasks: Tool = {
  id: "tasks",
  get label() {
    return tr("目标与作业")
  },
  icon: ListChecks,
  requiresConnection: true,
  mount(root, ctx) {
    const header = row()
    const details = el("div", "tool-list")
    root.append(header, details)
    const drafts = new Map<string, GoalDraft>()
    let stop: (() => void) | undefined
    let disposed = false
    function choose(id: string) {
      if (disposed) return
      stop?.()
      stop = undefined
      details.replaceChildren()
      if (!id) return
      const goal = el("section", "tool-card")
      const list = el("div", "tool-list")
      list.append(el("p", "muted", tr("正在读取后台作业…")))
      details.append(goal, el("h3", "", tr("后台作业")), list)
      const stopGoal = watchGoal(goal, id, drafts)
      const stopJobs = jobsFor(id, list)
      stop = () => {
        stopGoal()
        stopJobs()
      }
    }
    sessionSelect(choose)
      .then(select => {
        if (disposed) return
        if (ctx.sessionID) select.value = ctx.sessionID
        if (!select.value && select.length > 1) select.selectedIndex = 1
        const open = action(tr("打开会话"), () => ctx.openSession(select.value))
        open.disabled = !select.value
        select.addEventListener("change", () => {
          open.disabled = !select.value
        })
        header.append(
          select,
          open,
          action(tr("刷新"), () => choose(select.value)),
        )
        choose(select.value)
      })
      .catch(e => header.append(el("p", "problem", errorText(e))))
    return () => {
      disposed = true
      stop?.()
    }
  },
}
