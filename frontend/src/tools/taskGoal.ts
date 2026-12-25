import { rpc, subscribe } from "../api"
import { tr } from "../i18n"
import { button, el, errorText, modal } from "../ui"
import { action, field, row } from "./common"

interface Goal {
  id: string
  revision: number
  objective: string
  maxGoalRounds: number
  roundsStarted: number
  activation?: "armed" | "disarmed"
  phase: "active" | "paused" | "blocked" | "complete"
  blockedReason?: { message: string }
}

export interface GoalDraft {
  base: Goal | null
  text: string
  limit: string
}

const same = (a: Goal | null, b: Goal | null) => a?.id === b?.id && a?.revision === b?.revision
const limit = (goal: Goal | null) => String(goal?.maxGoalRounds ?? "")

export function watchGoal(section: HTMLElement, agentId: string, drafts: Map<string, GoalDraft>) {
  const draft = drafts.get(agentId)
  let base = draft?.base ?? null
  const objective = el("textarea")
  objective.placeholder = tr("描述这个会话需要完成的目标")
  objective.setAttribute("aria-label", tr("目标内容"))
  objective.value = draft?.text ?? ""
  const rounds = field(tr("自动轮次上限"), "number", draft?.limit)
  rounds.step = "1"

  const status = el("div", "", tr("正在读取会话目标…"))
  const editor = el("fieldset", "task-controls")
  const controls = el("fieldset", "task-controls")
  const streamError = el("p", "problem")
  const readError = el("p", "problem")
  const writeError = el("p", "problem")
  editor.append(streamError, readError, objective, rounds, controls, writeError)
  editor.disabled = true
  section.append(el("h3", "", tr("会话目标")), status, editor)

  let closed = false
  let saving = false
  let reading = false
  let pending = false
  let latest: Goal | null | undefined
  let dialog: ReturnType<typeof confirmClear> | undefined
  const dirty = () => objective.value !== (base?.objective ?? "") || rounds.value !== limit(base)

  function confirmClear(detail: string, clear: () => Promise<void>) {
    const view = modal(tr("清除会话目标？"))
    const confirm = button(tr("确定"), undefined, "danger")
    const retry = action(tr("刷新"), () => refresh())
    const problem = el("p", "problem")
    retry.hidden = true
    confirm.onclick = () => {
      if (view.open) void clear()
    }
    view.append(
      el("p", "", detail),
      problem,
      row(
        action(tr("取消"), () => view.close()),
        retry,
        confirm,
      ),
    )
    view.showModal()
    return { view, confirm, retry, problem }
  }

  function show(goal: Goal | null, discard = false) {
    if (latest && !same(latest, goal)) dialog?.view.close()
    latest = goal
    if (discard || !dirty()) {
      base = goal
      objective.value = goal?.objective ?? ""
      rounds.value = limit(goal)
    }
    const conflict = !same(base, goal)
    const disarmed = goal?.phase === "active" && goal.activation === "disarmed"
    status.replaceChildren()
    if (goal) {
      const phases = {
        active: tr("进行中"),
        paused: tr("已暂停"),
        blocked: tr("受阻"),
        complete: tr("已完成"),
      }
      status.append(
        el(
          "p",
          "muted",
          [
            phases[goal.phase],
            tr("自动轮次 {0} / {1}", goal.roundsStarted, goal.maxGoalRounds),
            disarmed && tr("尚未自动继续"),
          ]
            .filter(Boolean)
            .join(" · "),
        ),
      )
      if (goal.blockedReason) status.append(el("p", "problem", goal.blockedReason.message))
    }
    objective.readOnly = rounds.readOnly = !conflict && goal?.phase === "complete"
    const buttons = row()
    controls.replaceChildren(buttons)
    if (conflict) {
      status.append(
        el(
          "p",
          "problem",
          goal
            ? tr("目标已更新，未提交的修改仍在下方。请核对主机上的最新目标。")
            : tr("目标已清除，未提交的修改仍在下方。"),
        ),
      )
      if (goal) status.append(el("p", "task-prompt", goal.objective))
      buttons.append(action(tr("放弃修改"), () => show(goal, true)))
      if (goal && goal.id === base?.id && goal.phase !== "complete") {
        buttons.append(
          action(tr("保留修改并继续编辑"), () => {
            base = goal
            show(goal)
            objective.focus()
          }),
        )
      }
      return
    }
    if (!goal) buttons.append(action(tr("创建目标"), () => mutate("create"), "primary"))
    else {
      if (goal.phase !== "complete") {
        buttons.append(action(tr("保存修改"), () => mutate("edit"), "primary"))
        if (goal.phase === "active" && !disarmed) buttons.append(action(tr("暂停"), () => mutate("pause")))
        if (goal.phase === "paused" || disarmed) buttons.append(action(tr("继续"), () => mutate("resume")))
        buttons.append(action(tr("标记完成"), () => mutate("complete")))
      }
      buttons.append(
        action(
          tr("清除目标"),
          () => {
            dialog = confirmClear(goal.objective, () => mutate("clear"))
          },
          "danger",
        ),
      )
    }

    async function mutate(verb: string) {
      if (closed || saving || reading || controls.disabled || latest === undefined || !same(latest, goal))
        return
      const args: Record<string, unknown> = { agentId }
      if (goal) args.ref = { id: goal.id, revision: goal.revision }
      const submitting = verb === "edit" || verb === "create"
      if (submitting) {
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
      saving = editor.disabled = true
      if (dialog) dialog.confirm.disabled = true
      writeError.textContent = ""
      let submitted = false
      try {
        await rpc("goals/" + verb, args)
        if (verb === "clear") dialog?.view.close()
        submitted = submitting
      } catch (e) {
        writeError.textContent = errorText(e)
      } finally {
        saving = false
        await refresh(submitted)
      }
    }
  }

  // One read per selection at a time. An edge received during a read or
  // mutation invalidates that read and schedules a fresh one, never a write.
  async function refresh(submitted = false) {
    if (closed || saving) return
    pending = true
    if (reading) return
    reading = controls.disabled = true
    if (dialog) dialog.confirm.disabled = true
    while (pending && !closed) {
      pending = false
      try {
        const goal = await rpc<Goal | null>("goals/get", { agentId })
        if (closed || pending) continue
        show(goal, submitted)
        readError.textContent = ""
        controls.disabled = editor.disabled = false
      } catch (e) {
        if (closed || pending) continue
        if (latest === undefined) status.replaceChildren()
        readError.textContent = errorText(e)
      }
    }
    reading = false
    if (dialog?.view.open) {
      dialog.confirm.disabled = controls.disabled
      dialog.problem.textContent = readError.textContent || writeError.textContent
      dialog.retry.hidden = !readError.textContent
    }
  }

  const failed = (reason: string) => {
    if (!closed) streamError.textContent = tr("实时更新中断，请刷新 · {0}", errorText(reason))
  }
  const off = subscribe(
    "goal",
    { agentId },
    () => refresh(),
    failed,
    undefined,
    () => failed(tr("连接已断开")),
  )
  void refresh()
  return () => {
    closed = true
    off()
    dialog?.view.close()
    if (dirty()) drafts.set(agentId, { base, text: objective.value, limit: rounds.value })
    else drafts.delete(agentId)
  }
}
