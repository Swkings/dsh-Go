import { tr } from "../i18n"
import { requestCard } from "../requests"
import { el } from "../ui"
import { action } from "./common"
import type { Task } from "./companionTaskResults"

export function taskApproval(
  task: Task,
  run: (work: () => Promise<void>) => Promise<void>,
  request: (op: string, args: object) => Promise<any>,
) {
  const slot = el("div")
  const status = el("p", "muted", tr("主机正在等待审批。"))
  slot.append(status)
  if (
    task.agreement?.afterExit !== "continue" ||
    (task.kind !== "host.notes_to_todo" && task.kind !== "host.receipts_to_sheet")
  )
    return slot
  const { taskId, hostExecutionId, kind, taskRev: expectedTaskRev, approval } = task
  const target = { taskId, hostExecutionId, kind, expectedTaskRev, approval }
  const current = () => slot.closest("dialog")?.open

  const review = action(tr("查看审批"), () =>
    run(async () => {
      if (!current()) return
      const { event } = await request("taskApproval", target)
      if (!current()) return
      const form = requestCard(event, undefined, undefined, (occurrence, decision) =>
        run(async () => {
          if (!current() || !slot.contains(form)) return
          // A missing acknowledgment must never leave a second submit on the same card.
          slot.replaceChildren()
          await request("respondTaskApproval", { ...target, occurrence, decision })
          if (current()) {
            status.textContent = tr("已提交审批决定，请刷新查看任务进度。")
            slot.append(status)
          }
        }),
      )
      slot.replaceChildren(form)
    }),
  )
  slot.append(review)
  return slot
}
