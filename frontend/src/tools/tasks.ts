import { tr } from "../i18n"
import { ListChecks } from "lucide"
import { rpc, subscribe } from "../api"
import type { Tool } from "../shell"
import { el, errorText, modal, notify } from "../ui"
import { action, card, confirmAction, field, row, sessionSelect } from "./common"
import "./tasks.css"

export { schedules } from "./schedules"

interface Goal {
  id: string
  revision: number
  objective: string
  maxGoalRounds: number
  roundsStarted: number
  activation: "armed" | "disarmed"
  phase: "active" | "paused" | "blocked" | "complete"
  blockedReason?: { message: string }
}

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

const phases = {
  get active() {
    return tr("进行中")
  },
  get paused() {
    return tr("已暂停")
  },
  get blocked() {
    return tr("受阻")
  },
  get complete() {
    return tr("已完成")
  },
}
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

async function loadGoal(section: HTMLElement, agentId: string) {
  section.replaceChildren(el("p", "muted", tr("正在读取会话目标…")))
  try {
    const goal = await rpc<Goal | null>("goals/get", { agentId })
    section.replaceChildren(el("h3", "", tr("会话目标")))
    if (goal) {
      const progress = el(
        "p",
        "muted",
        [
          phases[goal.phase],
          tr("自动轮次 {0} / {1}", goal.roundsStarted, goal.maxGoalRounds),
          goal.phase === "active" && goal.activation === "disarmed" && tr("尚未自动继续"),
        ]
          .filter(Boolean)
          .join(" · "),
      )
      section.append(progress)
      if (goal.blockedReason) section.append(el("p", "problem", goal.blockedReason.message))
    }

    const objective = el("textarea")
    objective.placeholder = tr("描述这个会话需要完成的目标")
    objective.setAttribute("aria-label", tr("目标内容"))
    objective.value = goal?.objective ?? ""
    const rounds = field(tr("自动轮次上限"), "number", String(goal?.maxGoalRounds ?? ""))
    rounds.step = "1"
    const controls = el("fieldset", "task-controls")
    const actions = row(rounds)
    const error = el("p", "problem")
    const mutate = async (verb: string) => {
      const args: Record<string, unknown> = { agentId }
      // The Host compares the exact revision that the person reviewed.
      if (goal) args.ref = { id: goal.id, revision: goal.revision }
      if (verb === "edit" || verb === "create") {
        if (!objective.value.trim()) {
          objective.focus()
          return
        }
        if (!rounds.reportValidity()) return
        args.request = {
          objective: objective.value.trim(),
          ...(rounds.value && { maxGoalRounds: rounds.valueAsNumber }),
        }
      }
      controls.disabled = true
      try {
        await rpc("goals/" + verb, args)
        if (section.isConnected) await loadGoal(section, agentId)
      } catch (e) {
        error.textContent = errorText(e)
        controls.disabled = false
      }
    }
    if (!goal) actions.append(action(tr("创建目标"), () => mutate("create"), "primary"))
    else {
      if (goal.phase !== "complete") {
        actions.append(action(tr("保存修改"), () => mutate("edit"), "primary"))
        if (goal.phase === "active") actions.append(action(tr("暂停"), () => mutate("pause")))
        if (goal.phase !== "active" || goal.activation === "disarmed")
          actions.append(action(tr("继续"), () => mutate("resume")))
        actions.append(action(tr("标记完成"), () => mutate("complete")))
      } else {
        objective.readOnly = rounds.readOnly = true
      }
      actions.append(
        action(
          tr("清除目标"),
          () => confirmAction(tr("清除会话目标？"), goal.objective, () => mutate("clear")),
          "danger",
        ),
      )
    }
    controls.append(objective, actions, error)
    section.append(controls)
  } catch (e) {
    section.replaceChildren(el("h3", "", tr("会话目标")), el("p", "problem", errorText(e)))
  }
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
    let stop: (() => void) | undefined
    let disposed = false
    function choose(id: string) {
      stop?.()
      details.replaceChildren()
      if (!id) return
      const goal = el("section", "tool-card")
      const list = el("div", "tool-list")
      list.append(el("p", "muted", tr("正在读取后台作业…")))
      details.append(goal, el("h3", "", tr("后台作业")), list)
      void loadGoal(goal, id)
      stop = jobsFor(id, list)
    }
    sessionSelect(choose)
      .then(select => {
        if (disposed) return
        if (select.length > 1) select.selectedIndex = 1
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
