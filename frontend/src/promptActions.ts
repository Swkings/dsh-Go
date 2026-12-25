import { Pencil, RotateCcw } from "lucide"
import { api, type Message } from "./api"
import { Draft } from "./composer"
import { normalizeQuote, splitQuote } from "./quote"
import { reportFork } from "./fork"
import { tr } from "./i18n"
import { maskSecrets, withoutAppNotes } from "./privacy"
import { errorText, iconButton } from "./ui"

export type OpenBranch = (id: string, draft?: Draft, send?: boolean) => void

export function latestReply(messages: Message[]) {
  let i = messages.length - 1
  while (i >= 0 && (messages[i].role === "system" || messages[i].role === "command")) i--
  const reply = messages[i]
  if (reply?.role !== "assistant" || reply.forkSeq == null || !reply.text.trim()) return
  while (--i >= 0) {
    const prompt = messages[i]
    if (prompt.role !== "user") continue
    const refs = prompt.attachments ?? []
    if (refs.some(ref => ref.kind !== "image" || !ref.attachmentId)) return
    if (!withoutAppNotes(prompt.text).trim() && !refs.length) return
    if (maskSecrets(prompt.text) !== prompt.text) return
    return { reply, prompt }
  }
}

export function promptAction(
  source: string,
  scope: string,
  prompt: Message,
  resend: boolean,
  open: OpenBranch,
  status: (text: string) => void,
) {
  const action = resend ? iconButton(tr("重新回答"), RotateCcw) : iconButton(tr("编辑后重发"), Pencil)
  action.classList.add(resend ? "regenerate" : "edit-prompt")
  const current = () =>
    action.isConnected && !action.closest("[inert]") && !action.closest<HTMLElement>(".history")?.inert
  action.onclick = async () => {
    if (!current()) return
    action.disabled = true
    const draft = new Draft()
    try {
      const { body, quote } = splitQuote(maskSecrets(withoutAppNotes(prompt.text)))
      draft.text = body
      draft.quote = normalizeQuote(quote)
      const refs = prompt.attachments ?? []
      if (resend) {
        // Fetch every image before making a persistent branch on the Host.
        for (let i = 0; i < refs.length; i++) {
          draft.images.push(await api.previewAttachment(source, scope, prompt.seq, i))
          if (!current()) return
        }
      } else if (refs.length) draft.problem = tr("请重新添加原消息中的附件。")
      const result = await api.forkPrompt(source, scope, prompt.seq, !resend)
      if (!current()) return
      const send = resend && !result.queueStateUnknown && result.leftQueued === 0
      if (send) draft.originalPrompt = prompt.text
      open(result.sessionId, draft, send)
      reportFork(result)
    } catch (error) {
      if (current()) {
        const why = errorText(error)
        status(
          why.includes("session/prompt-cut-unavailable")
            ? tr("这条提问之前没有可用于分叉的历史。")
            : tr("分叉未确认 · {0}", why),
        )
      }
    } finally {
      action.disabled = false
    }
  }
  return action
}
