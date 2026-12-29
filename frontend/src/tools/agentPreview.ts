import { tr } from "../i18n"
import { maskSecrets, withoutAppNotes } from "../privacy"
import { el, errorText, modal } from "../ui"
import type { AgentTarget } from "./agentTarget"
import type { Frame } from "./agentTranscript"
import { action, row } from "./common"

type SavedSession = { id: string; title?: string; cwd?: string }
export type Preview = {
  messages: ({ role: "user" | "assistant" | "tool"; text: string } | { role: "request"; text?: never })[]
  hasEarlier: boolean
  omitted: boolean
}
type Connect = (op: "attach" | "open", args: Frame, origin?: HTMLDialogElement) => Promise<void>

export function showPreview(body: HTMLElement, page: Preview, lane = false) {
  if (page.hasEarlier) body.append(el("small", "muted", tr("仅显示最近的记录，更早的内容未加载。")))
  if (page.omitted) body.append(el("small", "muted", tr("部分内容已隐藏。")))
  if (!page.messages.length) {
    if (!page.omitted) body.append(el("p", "", tr("会话中暂无消息。")))
    return
  }
  const log = el("div", "agent-log")
  for (const { role, text } of page.messages) {
    if (role === "request") {
      log.append(el("div", "agent-message notice", tr("历史审批或提问，无法在预览中处理。")))
    } else if (role === "tool") {
      log.append(el("div", "agent-message notice", tr("工具") + " · " + maskSecrets(text)))
    } else {
      const item = el("div", "agent-message " + role)
      item.append(
        el("small", "muted", role === "user" ? (lane ? tr("任务") : tr("你")) : lane ? tr("子代理") : "Agent"),
        el("div", "plain", maskSecrets(text)),
      )
      log.append(item)
    }
  }
  body.append(log)
  log.scrollTop = log.scrollHeight
}

export function agentHistory({ agent, peer }: AgentTarget, backend: string, connect: Connect) {
  const dialog = modal(peer ? tr("恢复会话") : tr("查看历史"))
  dialog.classList.add("agent-history")
  const sessions = el("div", "tool-list agent-saved")
  const subtitle = el("p", "muted", tr("正在读取历史会话…"))
  const body = el("div", "tool-list")
  body.append(subtitle, sessions)
  dialog.append(body)
  dialog.showModal()

  const title = (entry: SavedSession) => maskSecrets(withoutAppNotes(entry.title ?? "").trim() || entry.id)

  async function select(entry: SavedSession) {
    const { id: sessionId, cwd } = entry
    const args = { backend, target: { kind: "resume", sessionId, cwd } }
    if (peer) {
      dialog.close()
      await connect("open", args)
      return
    }
    const status = el("p", "", tr("正在打开会话…"))
    const back = action(tr("返回列表"), () => body.replaceChildren(subtitle, sessions))
    body.replaceChildren(el("strong", "", title(entry)))
    if (cwd) body.append(el("small", "muted", maskSecrets(cwd)))
    body.append(status)
    try {
      await connect("attach", { key: backend + "/" + sessionId }, dialog)
      return
    } catch (error) {
      if (!dialog.open) return
      if ((error instanceof Error ? error.message : error) !== "not-live") {
        status.textContent = errorText(error)
        body.append(back)
        return
      }
    }

    // Only not-live proves the session is dormant. Preview failures never start a CLI.
    status.textContent = tr("正在读取历史会话…")
    const controls = row(back)
    body.append(controls)
    try {
      const preview = await agent<Preview>("preview", { backend, sessionId, ...(cwd ? { cwd } : {}) })
      if (!dialog.open || !status.isConnected) return
      status.textContent = tr("只读")
      showPreview(body, preview)
    } catch (error) {
      if (!dialog.open || !status.isConnected) return
      const code = error instanceof Error ? error.message : error
      if (code === "unsupported" || code === "unknown-op")
        status.textContent = tr("此 Agent 或主机不支持历史预览。")
      else if (code === "agent-preview-unreadable") status.textContent = tr("无法读取此会话的历史记录。")
      else {
        status.textContent = errorText(error)
        return
      }
    }
    const hint = el("small", "muted", tr("恢复会话会启动本机 Agent 进程。"))
    const resume = action(
      tr("启动并恢复"),
      async () => {
        back.disabled = true
        hint.textContent = tr("正在打开会话…")
        try {
          await connect("open", args, dialog)
        } catch (error) {
          back.disabled = false
          hint.className = "problem"
          hint.textContent = errorText(error)
        }
      },
      "primary",
    )
    controls.append(resume)
    body.append(hint, controls)
  }

  void agent<{ sessions: SavedSession[] }>("sessions", { backend })
    .then(data => {
      if (!dialog.open) return
      subtitle.textContent = !data.sessions.length
        ? tr("暂无可恢复的会话")
        : peer
          ? tr("选择要恢复的会话")
          : tr("运行中的会话会直接连接，其余会话先只读预览。")
      for (const entry of data.sessions) {
        const b = action(title(entry), () => select(entry))
        if (entry.cwd) b.append(el("small", "muted", maskSecrets(entry.cwd)))
        sessions.append(b)
      }
    })
    .catch(error => (subtitle.textContent = errorText(error)))
  return dialog
}
