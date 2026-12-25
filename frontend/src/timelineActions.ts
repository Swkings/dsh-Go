import * as service from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr, translatedLabels } from "./i18n"
import { maskSecrets } from "./privacy"
import {
  sameTarget,
  statusLabel,
  type Annotation,
  type Report,
  type Target,
  type Task,
  type Tree,
  type View,
} from "./timelineData"

export type Subject = { tree: Tree; task?: Task } | { report: Report }
export type Edit =
  | { action: "annotate"; target: Target; text: string }
  | { action: "control"; target: Target; intent: "pause" | "resume"; text: string }
  | { action: "priority"; tree: string; task: string; priority: string | null }
  | { action: "remove"; tree: string }
  | { action: "import"; content: string; copy: boolean; continue: boolean }

export function subject(view: View, target: Target): Subject | undefined {
  if (target.kind === "report") {
    const report = view.reports.find(r => r.id === target.report)
    return report ? { report } : undefined
  }
  const tree = view.trees.find(t => t.id === target.tree)
  if (!tree) return
  if (target.kind === "tree") return { tree }
  const task = tree.byId.get(target.task)
  return task ? { tree, task } : undefined
}

export function requestText(intent: "pause" | "resume") {
  return intent === "pause"
    ? tr(
        "请在安全节点暂停此范围内进行中或待开始的任务，并记录原因。保留已保存的进度和现有阻塞状态。如果还有用户要求的其他工作，请继续处理，否则结束本轮。",
      )
    : tr("继续所选范围内的任务，保留进度。先检查阻塞依赖，再将可执行叶任务设为进行中。")
}

function shorten(body: string) {
  if (body.length <= 200) return body
  return body.slice(0, 200).replace(/[\uD800-\uDBFF]$/, "") + "…"
}

// Use the owner's saved reference, not a local request ID. The report
// fields come from the projection the user was discussing.
export function prompt(item: Subject, note: Annotation, context: unknown, control: boolean) {
  const info = context && typeof context === "object" ? (context as Record<string, unknown>) : {}
  const line = (key: string) => (typeof info[key] === "string" ? info[key] : "")
  const lines: string[] = []
  if ("report" in item) {
    const r = item.report
    const period = line("start") && line("end") ? line("start") + " – " + line("end") + " (" + r.id + ")" : r.id
    lines.push(tr("报告") + ": " + period, tr("进度") + ": " + r.progress.join(" "))
    if (r.uncertainties.length) lines.push(tr("待定事项") + ": " + r.uncertainties.join(" "))
    if (r.userActions.length) lines.push(tr("你可以做的事") + ": " + r.userActions.join(" "))
  } else {
    const { tree, task } = item
    if (task) {
      const label = line("taskTitle") || task.title
      lines.push(tr("任务") + ": " + label + " (" + task.id + ") · " + statusLabel(line("status") || task.status))
    }
    lines.push(tr("计划") + ": " + (line("treeTitle") || tree.title) + " (" + tree.id + ")")
    const latest = line("note") || task?.note
    const body = latest || line("description") || task?.description
    if (body) lines.push((latest ? tr("最近进展") : tr("详情")) + ": " + shorten(body))
  }
  lines.push(tr("回复引用") + ": " + note.id)
  const title = tr("时间线") + " · " + (control ? tr("工作控制") : tr("讨论"))
  const content = control
    ? [note.text + "\n" + tr("记录任务状态的变化，再使用回复引用通过 timeline_reply 说明结果或阻碍。")]
    : [
        tr("请在安全节点处理用户留言，使用回复引用通过 timeline_reply 保存结果，然后继续当前工作。"),
        tr("用户留言") + ":\n" + note.text,
      ]
  return [title, maskSecrets(lines.join("\n")), ...content].join("\n\n")
}

interface Feedback {
  text: string
  warning?: boolean
  tree?: string
}
const errors = translatedLabels({
  "timeline/busy": "会话正在处理另一项操作，请稍后重试。",
  "timeline/unavailable": "当前连接不支持修改时间线。",
  "timeline/forbidden": "主机不允许修改这条时间线。",
  "dsh/disconnected": "主机已断开，请重新连接。",
  "dsh/invalid-timeline-edit": "时间线请求无效，请检查内容。",
})
export function failure(error: unknown) {
  return (
    errors[error instanceof Error ? error.message : String(error)] ??
    tr("主机未确认操作结果。请刷新核对，不要重复提交。")
  )
}

export async function commit(
  id: string,
  scope: string,
  input: Edit,
  view: View,
  current: () => boolean,
): Promise<Feedback> {
  const result = await service.TimelineEdit(id, scope, input)
  if (!result) throw new Error("timeline/unavailable")
  switch (input.action) {
    case "priority":
      return { text: tr("优先级已保存。") }
    case "import":
      if (input.continue && !result.notified)
        return { tree: result.tree, text: tr("任务树已变更，但无法确认 DSH 是否收到通知。"), warning: true }
      return { tree: result.tree, text: result.reused ? tr("已使用此前导入的任务树。") : tr("任务树已导入。") }
    case "remove":
      if (!result.removed) return { text: tr("这一项已不在时间线里"), warning: true }
      if (!result.notified && !result.draft)
        return { text: tr("任务树已变更，但无法确认 DSH 是否收到通知。"), warning: true }
      return { text: tr("任务树已删除。") }
  }
  const control = input.action === "control"
  const note = result.annotation as Annotation
  if (control ? !result.dispatch : note.reply != null) return { text: tr("该请求已保存，无需再次通知 DSH。") }
  const unconfirmed = {
    text: tr("已保存到时间线，无法确认 DSH 是否收到通知。请先核对会话，不要重复发送。"),
    warning: true,
  }
  const target = subject(view, input.target)
  if (!current() || !target || !sameTarget(note.target, input.target) || note.text !== input.text)
    return unconfirmed
  try {
    const message = prompt(target, note, result.context, control)
    const status = await service.TimelineNotify(id, scope, note.id, message)
    if (status === "accepted")
      return { text: control ? tr("已告诉 DSH，它会在安全的节点处理") : tr("留言已发给 DSH") }
    if (status === "receiptFailed")
      return { text: tr("已保存请求，但无法更新投递回执。请核对会话，不要重复发送。"), warning: true }
  } catch {
    // A failed acknowledgement does not mean admission failed. Never replay.
  }
  return unconfirmed
}
