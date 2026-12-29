import { rpc, subscribe } from "../api"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, errorText, modal } from "../ui"
import { action, field, row } from "./common"

export interface Goal {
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

export function watchGoal(
  section: HTMLElement,
  agentId: string,
  drafts: Map<string, GoalDraft>,
  dock?: { scope: string; update: (goal: Goal | null) => void },
) {
  const target = dock ? { agentId, scope: dock.scope } : { agentId }
  const text = (goal: Goal | null) => (dock ? maskSecrets(goal?.objective ?? "") : (goal?.objective ?? ""))
  const draft = drafts.get(agentId)
  let base = draft?.base ?? null
  const objective = el("textarea")
  objective.placeholder = tr("描述这个会话需要完成的目标")
  objective.setAttribute("aria-label", tr("目标内容"))
  objective.value = draft?.text ?? ""
  const rounds = field(tr("自动轮次上限"), "number", draft?.limit)
  rounds.step = "1"
  rounds.hidden = !!dock

  const status = el("div", "", tr("正在读取会话目标…"))
  const editor = el("fieldset", "task-controls")
  const controls = el("fieldset", "task-controls")
  const streamError = el("p", "problem")
  const readError = el("p", "problem")
  const writeError = el("p", "problem")
  editor.append(streamError, readError, objective, rounds, controls, writeError)
  editor.disabled = true
  if (!dock) section.append(el("h3", "", tr("会话目标")))
  section.append(status, editor)

  let closed = false
  let saving = false
  let reading = false
  let pending = false
  let latest: Goal | null | undefined
  let dialog: ReturnType<typeof confirmClear> | undefined
  const dirty = () => objective.value !== text(base) || rounds.value !== limit(base)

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
    if (dock) {
      if (!goal || goal.phase === "complete") {
        dialog?.view.close()
        base = latest = null
        objective.value = rounds.value = ""
        controls.replaceChildren()
        status.replaceChildren()
        dock.update(null)
        return
      }
      dock.update(goal)
    }
    latest = goal
    const description = text(goal)
    const redacted = goal && description !== goal.objective
    if (discard || !dirty()) {
      base = goal
      objective.value = description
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
            dock && disarmed ? tr("已暂停") : phases[goal.phase],
            tr("自动轮次 {0} / {1}", goal.roundsStarted, goal.maxGoalRounds),
            disarmed && tr("尚未自动继续"),
          ]
            .filter(Boolean)
            .join(" · "),
        ),
      )
      if (typeof goal.blockedReason?.message === "string")
        status.append(el("p", "problem", maskSecrets(goal.blockedReason.message)))
      if (redacted) status.append(el("p", "muted", tr("目标含已遮挡的内容，无法在此编辑。")))
    }
    objective.readOnly = rounds.readOnly = !!redacted || (!conflict && goal?.phase === "complete")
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
      if (goal) status.append(el("p", "task-prompt", description))
      buttons.append(action(tr("放弃修改"), () => show(goal, true)))
      if (goal && !redacted && goal.id === base?.id && goal.phase !== "complete") {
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
        if (!redacted) buttons.append(action(tr("保存修改"), () => mutate("edit"), "primary"))
        if (goal.phase === "active" && !disarmed) buttons.append(action(tr("暂停"), () => mutate("pause")))
        if (goal.phase === "paused" || disarmed) buttons.append(action(tr("继续"), () => mutate("resume")))
        if (!dock) buttons.append(action(tr("标记完成"), () => mutate("complete")))
      }
      buttons.append(
        action(
          tr("清除目标"),
          () => {
            if (!closed && (!dock || section.closest("dialog[open]")))
              dialog = confirmClear(description, () => mutate("clear"))
          },
          "danger",
        ),
      )
    }

    async function mutate(verb: string) {
      if (closed || saving || reading || controls.disabled || latest === undefined || !same(latest, goal))
        return
      if (dock && !section.closest("dialog[open]")) return
      const args: Record<string, unknown> = { ...target }
      if (goal) args.ref = { id: goal.id, revision: goal.revision }
      const submitting = verb === "edit" || verb === "create"
      if (submitting) {
        if (!objective.value.trim()) {
          objective.focus()
          return
        }
        if (!dock && !rounds.reportValidity()) return
        args.request = {
          objective: objective.value.trim(),
          ...(!dock && rounds.value && { maxGoalRounds: rounds.valueAsNumber }),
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
        const goal = await rpc<Goal | null>("goals/get", target)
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
    if (retry) retry.hidden = !streamError.textContent && !readError.textContent
    if (dialog?.view.open) {
      dialog.confirm.disabled = controls.disabled
      dialog.problem.textContent = readError.textContent || writeError.textContent
      dialog.retry.hidden = !readError.textContent
    }
  }

  const failed = (reason: string) => {
    if (closed) return
    streamError.textContent = tr("实时更新中断，请刷新 · {0}", errorText(reason))
    if (retry) retry.hidden = false
  }
  const follow = () =>
    subscribe(
      "goal",
      target,
      () => refresh(),
      failed,
      undefined,
      () => failed(tr("连接已断开")),
    )
  // The tasks page already owns its refresh action. The sheet has no such header.
  const retry =
    dock &&
    action(tr("刷新"), () => {
      if (closed || reading || saving) return
      if (streamError.textContent) {
        off()
        streamError.textContent = ""
        off = follow()
      }
      return refresh()
    })
  if (retry) {
    retry.hidden = true
    section.append(retry)
  }
  let off = follow()
  void refresh()
  return () => {
    closed = true
    off()
    dialog?.view.close()
    if (dirty()) drafts.set(agentId, { base, text: objective.value, limit: rounds.value })
    else drafts.delete(agentId)
  }
}
