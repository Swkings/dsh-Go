import type { Draft } from "../composer"
import { tr } from "../i18n"
import { maskSecrets, withoutAppNotes } from "../privacy"
import { el, errorText, modal, notify } from "../ui"
import type { AgentTarget } from "./agentTarget"
import type { Frame } from "./agentTranscript"
import { action } from "./common"
import { instructionFiles } from "./agentInstructions"

export type Transfer = {
  backends: Frame[]
  handoff: (backend: string, text: string) => Promise<void>
  draft: string
}

function issue(error: unknown) {
  const code = errorText(error)
  if (/unknown-op|unsupported/.test(code)) return tr("当前主机不支持此操作，请更新 Agent 主机。")
  if (code.includes("handoff-too-large")) return tr("交接记录过大，主机无法返回。")
  if (code.includes("agent-invalid-handoff")) return tr("交接记录与当前会话不符。")
  return code
}

// Use the same excerpt sizes as the Flutter client. Commands are outcomes,
// never evidence that a check passed. No command output, file bodies or diffs.
export function handoffDraft(packet: Frame, source: string) {
  function clip(value: string) {
    const text = maskSecrets(withoutAppNotes(value))
    if (text.length <= 400) return text.trim()
    return (
      text
        .slice(0, 400)
        .replace(/[\uD800-\uDBFF]$/, "")
        .trim() + "…"
    )
  }
  const lines = [tr("请接着 {0} 的工作继续。以下摘自该会话保留的记录。", source)]
  function block(label: string, items: string[]) {
    if (items.length) lines.push("", label, ...items.map(item => "- " + item))
  }
  function texts(rows: Frame[]) {
    return rows
      .filter(row => typeof row.text === "string")
      .map(row => clip(row.text))
      .filter(Boolean)
  }
  const goal = packet.goals[0]?.objective
  if (typeof goal === "string" && goal.trim()) block(tr("目标内容"), [clip(goal)])
  block(tr("最近的用户要求"), texts(packet.userMessages).slice(-6))
  block(tr("标为已完成"), texts(packet.completed))
  block(tr("待办事项"), texts(packet.todo))
  const files = new Set<string>()
  for (const file of packet.files) {
    if (["changed", "move-target", "deliverable"].includes(file.kind) && typeof file.path === "string") {
      files.add(maskSecrets(file.path))
      if (files.size === 30) break
    }
  }
  block(tr("改动与交付文件"), [...files])
  const checks = (packet.verifications as Frame[]).filter(v => typeof v.title === "string" && v.title.trim())
  block(
    tr("执行过的命令"),
    checks.slice(-8).map(v => {
      const exit = Number.isInteger(v.exitCode) ? tr("退出码 {0}", v.exitCode) : tr("退出码未知")
      return clip(v.title) + " (" + (v.isError ? tr("执行失败") + " · " : "") + exit + ")"
    }),
  )
  lines.push("", tr("请先核对当前状态，再告诉我你打算怎么继续。"))
  return lines.join("\n")
}

export function agentTransfer(
  controls: HTMLElement,
  snapshot: Frame,
  { agent, peer }: AgentTarget,
  transfer: Transfer,
  draft: Draft,
) {
  const dialogs = new Set<HTMLDialogElement>()
  const host = peer ? tr("远端 · {0}", peer) : tr("本机")
  const source = [host, snapshot.backendId, snapshot.sessionId || snapshot.key, snapshot.cwd].filter(Boolean)
  function dialog(title: string) {
    const d = modal(title)
    d.classList.add("agent-transfer")
    d.append(el("p", "muted", source.join(" · ")))
    dialogs.add(d)
    d.addEventListener("close", () => dialogs.delete(d))
    return d
  }

  async function preview() {
    if (draft.text || draft.images.length || draft.sending || draft.loading) {
      notify(tr("请先处理当前输入框中的草稿。"))
      return
    }
    const targets = transfer.backends.filter(
      b => b.id !== snapshot.backendId && b.installed && !b.stale && b.install?.version == null,
    )
    const d = dialog(tr("换个 Agent 接着做"))
    const info = el("p", "muted", tr("正在读取…"))
    d.append(info)
    d.showModal()
    if (!targets.length) {
      info.textContent = tr("这台主机上还没有其他可用的 Agent。")
      return
    }
    try {
      const packet = await agent("handoff", { key: snapshot.key })
      if (!d.open) return
      const from = packet.source
      if (
        from.backendId !== snapshot.backendId ||
        from.sessionId !== snapshot.sessionId ||
        from.key !== snapshot.key
      ) {
        throw new Error(tr("交接记录与当前会话不符。"))
      }
      const select = el("select")
      select.setAttribute("aria-label", tr("目标 Agent"))
      for (const b of targets) select.add(new Option(b.label || b.id, b.id))
      const text = el("textarea")
      text.setAttribute("aria-label", tr("交接草稿"))
      text.spellcheck = false
      text.value = handoffDraft(packet, from.backendId)
      info.textContent = tr("摘自主机保留的 {0} 条事件。请核对草稿并删除敏感内容。", from.eventCount)
      const warning = el("p", "problem")
      const close = d.querySelector("header button") as HTMLButtonElement
      const prepare = action(
        tr("在新会话中打开草稿"),
        async () => {
          if (!d.open || !text.value.trim()) return
          warning.textContent = ""
          select.disabled = text.readOnly = close.disabled = true
          try {
            await transfer.handoff(select.value, text.value)
          } catch (error) {
            warning.textContent = issue(error)
          } finally {
            select.disabled = text.readOnly = close.disabled = false
          }
        },
        "primary",
      )
      d.oncancel = event => {
        if (close.disabled) event.preventDefault()
      }
      text.oninput = () => (prepare.disabled = !text.value.trim())
      d.append(
        el("strong", "", tr("目标 Agent")),
        select,
        text,
        el("p", "muted", tr("新会话沿用当前工作目录。草稿只放入输入框，由你决定是否发送。")),
        warning,
        prepare,
      )
    } catch (error) {
      info.textContent = issue(error)
      info.className = "problem"
    }
  }

  controls.append(
    action(tr("交接草稿"), preview),
    action(tr("指令文件"), () => instructionFiles(dialog, agent, snapshot.key, issue)),
  )
  return () => {
    for (const d of dialogs) d.close()
    dialogs.clear()
  }
}
