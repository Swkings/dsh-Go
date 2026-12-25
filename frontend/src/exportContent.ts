import { tr } from "./i18n"
import type { Message } from "./api"
import { attachmentName } from "./attachment"
import { maskSecrets, withoutAppNotes } from "./privacy"

export function redact(text: string) {
  return maskSecrets(text)
    .replace(/(^|[^\w.~-])\/(?:home|Users)\/[^/\s"'<>]+/g, "$1~")
    .replace(/\b[a-z]:\\Users\\[^\\/\s"<>|:*?]+/gi, "~")
    .replace(/\/data\/(?:user\/\d+|data)\/[\w.]+/g, "…")
}

function omitImages(text: string) {
  if (!text.includes("![")) return text
  let fence = ""
  let maxIndent = 0
  return text
    .split("\n")
    .map(line => {
      const trimmed = line.trimStart()
      const indent = line
        .slice(0, line.length - trimmed.length)
        .split("")
        .reduce((width, char) => width + (char === "\t" ? 4 - (width % 4) : 1), 0)
      if (fence) {
        const mark = trimmed.trimEnd()
        if (indent <= maxIndent && mark.length >= fence.length && mark === fence[0].repeat(mark.length)) fence = ""
        return line
      }
      const mark = /^`{3,}|^~{3,}/.exec(trimmed)?.[0]
      if (mark && (mark[0] === "~" || !trimmed.includes("`", mark.length))) {
        fence = mark
        maxIndent = Math.max(3, indent)
        return line
      }
      return line.replace(/!\[([^\]\n]*)\]\((?:[^()\s]|\([^()\s]*\))+(?:\s+"[^"\n]*")?\)/g, (_, alt: string) =>
        alt.trim() ? "〔" + alt.trim() + "〕" : "",
      )
    })
    .join("\n")
}

export function messageText(message: Message) {
  const text = message.role === "user" ? withoutAppNotes(message.text) : message.text
  return [omitImages(redact(text)), ...(message.attachments ?? []).map(ref => redact(attachmentName(ref)))]
    .filter(Boolean)
    .join("\n")
}

const labels: Record<string, string> = {
  get user() {
    return tr("我")
  },
  assistant: "DSH",
  get tool() {
    return tr("工具")
  },
  get system() {
    return tr("系统")
  },
}

export function conversationText(title: string, messages: Message[], thinking = false, tools = false) {
  const lines = [redact(title)]
  for (const message of messages) {
    if (message.role === "tool" && !tools) continue
    const parts = [labels[message.role]]
    if (thinking && message.reasoning) parts.push(tr("〔思考〕{0}", redact(message.reasoning)))
    const text = messageText(message)
    if (text) parts.push(text)
    if (parts.length > 1) lines.push(parts.join("\n"))
  }
  return lines.join("\n\n")
}
