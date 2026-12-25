import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { button, el, modal } from "./ui"
import { failure, requestText, subject, type Edit } from "./timelineActions"
import type { Target, View } from "./timelineData"
import { line, range, type Action } from "./timelineView"

const sizeLimit = 2 * 1024 * 1024
const actions = {
  get pause() {
    return tr("暂停")
  },
  get resume() {
    return tr("继续")
  },
  get annotate() {
    return tr("留言")
  },
  get priority() {
    return tr("优先级")
  },
  get import() {
    return tr("导入任务树")
  },
  get remove() {
    return tr("删除任务树")
  },
}

function option(label: string) {
  const toggle = el("input")
  toggle.type = "checkbox"
  const field = el("label", "timeline-option")
  field.append(toggle, el("span", "", label))
  return { toggle, field }
}

export function editor(mode: Action, target: Target | undefined, view: View, send: (edit: Edit) => Promise<void>) {
  const transfer = mode === "remove" || mode === "import"
  const original = target && subject(view, target)
  const about = !original
    ? ""
    : "report" in original
      ? range(original.report)
      : (original.task?.title ?? original.tree.title)
  const box = modal(actions[mode])
  box.className = "timeline-editor"
  const form = el("fieldset")
  const error = el("p", "problem")
  error.setAttribute("role", "alert")
  const reason = el("small")
  const cancel = button(tr("取消"))
  cancel.onclick = () => box.close()
  const submit = button(actions[mode], undefined, mode === "remove" ? "danger" : "primary")
  let edit: () => Edit | undefined = () => undefined
  let busy = false
  let canEdit = true
  let blocked = false
  function refresh() {
    if (busy) return
    submit.disabled = !canEdit || blocked || !edit()
    reason.textContent = !canEdit
      ? tr("这一项已不在时间线里")
      : blocked
        ? tr("请先等当前回合结束，再导入或删除任务树。")
        : ""
  }
  function update(next: View, editable: boolean, running: boolean) {
    canEdit = editable
    if (target && original) {
      const current = subject(next, target)
      if (!current) canEdit = false
      else if ("tree" in current) {
        const item = current.task ?? current.tree
        if (item.title !== about) canEdit = false
        if (mode === "pause" || mode === "resume") {
          const status = item.measure.status
          if (status === "done" || (status === "paused") !== (mode === "resume")) canEdit = false
        }
      }
    }
    blocked = transfer && running
    refresh()
  }

  if (about) form.append(el("strong", "", tr("关于「{0}」", maskSecrets(about))))
  if (mode === "import") {
    const choice = el("input")
    choice.type = "file"
    choice.accept = ".json,application/json"
    choice.setAttribute("aria-label", tr("导入任务树"))
    const review = el("div", "timeline-review")
    const copy = option(tr("若已导入，仍创建新副本"))
    const proceed = option(tr("导入后发送会话消息，请 DSH 继续工作"))
    const hint = tr("选择 DSH 导出的 .timeline.json 文件，最大 2 MiB。")
    let content = ""
    edit = () =>
      content
        ? { action: "import", content, copy: copy.toggle.checked, continue: proceed.toggle.checked }
        : undefined
    choice.onchange = async () => {
      content = error.textContent = ""
      review.replaceChildren()
      copy.toggle.checked = proceed.toggle.checked = false
      refresh()
      const file = choice.files?.[0]
      if (!file) return
      try {
        if (file.size > sizeLimit) throw new Error()
        const text = new TextDecoder("utf-8", { fatal: true }).decode(await file.arrayBuffer())
        if (!box.open || file !== choice.files?.[0]) return
        const data = JSON.parse(text)
        if (
          data?.format !== "dsh-timeline-tree" ||
          data.version !== 1 ||
          typeof data.title !== "string" ||
          !data.title.trim() ||
          !Array.isArray(data.tasks) ||
          (data.discussions != null && !Array.isArray(data.discussions))
        )
          throw new Error()
        // Keep the exact checkpoint bytes for the host. A separately masked
        // view is shown for review and must not overwrite the source.
        review.append(
          el("strong", "", maskSecrets(data.title)),
          el(
            "small",
            "",
            tr("任务") + " " + data.tasks.length + " · " + tr("讨论") + " " + (data.discussions?.length ?? 0),
          ),
          el("pre", "", maskSecrets(text)),
        )
        content = text
      } catch {
        if (!box.open || file !== choice.files?.[0]) return
        error.textContent = hint
      }
      refresh()
    }
    form.append(
      el("p", "", hint),
      choice,
      review,
      copy.field,
      proceed.field,
      el("p", "", tr("将完整文件发送到当前主机，作为独立计划导入。请先核对任务、讨论和文件中的隐私信息。")),
    )
    submit.textContent = tr("确认导入")
  } else if (mode === "remove" && target?.kind === "tree") {
    form.append(
      el(
        "p",
        "",
        tr(
          "将删除计划「{0}」及其讨论，并通知 DSH。会话和报告会保留，恢复计划需要已有的导出副本。",
          maskSecrets(about),
        ),
      ),
    )
    submit.textContent = tr("确认删除")
    edit = () => ({ action: "remove", tree: target.tree })
  } else if (mode === "priority" && target?.kind === "task" && original && "tree" in original) {
    const priority = el("select")
    priority.setAttribute("aria-label", tr("优先级"))
    priority.add(new Option(tr("无"), ""))
    for (const v of ["P0", "P1", "P2", "P3"]) priority.add(new Option(v, v))
    const current = original.task!.priority
    priority.value = current
    priority.onchange = refresh
    edit = () =>
      current === priority.value
        ? undefined
        : { action: "priority", tree: target.tree, task: target.task, priority: priority.value || null }
    form.append(priority)
    submit.textContent = tr("保存")
  } else if (mode === "annotate" && target) {
    const input = el("textarea")
    input.rows = 5
    input.placeholder = tr("想让 DSH 知道什么…")
    input.setAttribute("aria-label", tr("留言"))
    input.autocomplete = "off"
    input.oninput = () => {
      const text = input.value.trim()
      error.textContent =
        text.length > 4000
          ? tr("留言最多 4000 个字符。")
          : maskSecrets(text) !== text
            ? tr("可能包含私密信息，请修改后再提交。")
            : ""
      refresh()
    }
    edit = () => {
      const text = input.value.trim()
      return text && text.length <= 4000 && maskSecrets(text) === text
        ? { action: "annotate", target, text }
        : undefined
    }
    form.append(
      input,
      el("p", "", tr("留言存进时间线，DSH 会在安全的节点看并回复")),
      el("p", "", tr("此操作会在当前会话中发送一条消息。")),
    )
    submit.textContent = tr("发送")
  } else if ((mode === "pause" || mode === "resume") && target) {
    const text = requestText(mode)
    form.append(
      el(
        "p",
        "",
        mode === "pause" ? tr("DSH 会在安全的节点停下，已做的进度都保留") : tr("DSH 会从停下的地方接着做"),
      ),
      el("blockquote", "", text),
      el("p", "", tr("此操作会在当前会话中发送一条消息。")),
    )
    edit = () => ({ action: "control", intent: mode, target, text })
  }

  submit.onclick = async () => {
    if (!box.open || busy || !canEdit || blocked) return
    const request = edit()
    if (!request) return
    busy = true
    submit.disabled = cancel.disabled = form.disabled = true
    reason.textContent = tr("正在处理…")
    error.textContent = ""
    try {
      await send(request)
      box.close()
    } catch (e) {
      if (!box.open) return
      error.textContent = failure(e)
      const code = e instanceof Error ? e.message : String(e)
      if (code === "timeline/busy" || code === "dsh/invalid-timeline-edit") {
        form.disabled = busy = false
        refresh()
      }
      // A lost response can follow a committed owner edit. Never let a
      // second click generate another ID for an unconfirmed mutation.
      cancel.disabled = false
    } finally {
      if (busy) reason.textContent = ""
    }
  }
  box.append(form, reason, error, line(cancel, submit))
  box.showModal()
  form.querySelector<HTMLElement>("input,select,textarea")?.focus()
  return { box, update }
}
