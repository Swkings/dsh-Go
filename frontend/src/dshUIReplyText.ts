// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_reply.dart. See THIRD_PARTY_NOTICES.md.
import { tr } from "./i18n"

const marker = "[dsh-ui reply]"
export type UIReply = {
  kind: "choice" | "confirm" | "cancel" | "form"
  title: string
  value: string
  other: string
}

export function flatLabel(value: string) {
  return value.replace(/\s*[\r\n]+\s*/g, " ").trim()
}

export function replyText(reply: UIReply) {
  const title = flatLabel(reply.title),
    value = flatLabel(reply.value),
    other = flatLabel(reply.other)
  const head = title ? marker + " " + title : marker
  switch (reply.kind) {
    case "choice":
      return [head, value && tr("选择：{0}", value), other && tr("其他：{0}", other)].filter(Boolean).join("\n")
    case "form":
      return head + "\n" + tr("提交：{0}", value)
    case "confirm":
      return head + "\n" + (value && value !== tr("确认") ? tr("确认：{0}", value) : tr("确认"))
    case "cancel":
      return head + "\n" + (value && value !== tr("取消") ? tr("取消：{0}", value) : tr("取消"))
  }
}

// An imported transcript may come from any supported client language.
const words = {
  choice: ["选择", "Select", "Selección", "選択", "선택", "Выбор"],
  other: ["其他", "Other", "Otro", "その他", "기타", "Другое"],
  confirm: ["确认", "Confirm", "Confirmación", "Confirmar", "確認", "확인", "Подтвердить"],
  cancel: ["取消", "Cancel", "Cancelación", "Cancelar", "キャンセル", "취소", "Отмена"],
  form: ["提交", "Submit", "Enviar", "送信", "제출", "Отправить"],
}
function part(line: string) {
  const match = /^([^:：]+?)(?:\s*[:：]\s*(.*))?$/.exec(line)
  if (!match) return
  for (const [key, labels] of Object.entries(words)) {
    if (labels.includes(match[1])) return { kind: key as keyof typeof words, value: match[2] || "" }
  }
}

export function parseReply(source: string): UIReply | undefined {
  const text = source.trimStart()
  if (!text.startsWith(marker)) return
  const [head, ...lines] = text
    .split(/\r?\n/)
    .map(line => line.trim())
    .filter(Boolean)
  const title = flatLabel(head.slice(marker.length))
  const line = part(lines[0] || "")
  // Never replace extra text a user wrote with a shorter chip.
  if (!line || lines.length > 2) return
  if (lines.length === 2) {
    const second = part(lines[1])
    if (line.kind !== "choice" || second?.kind !== "other") return
    return { ...line, kind: "choice", title, other: second.value }
  }
  if (line.kind === "other") return { kind: "choice", value: "", title, other: line.value }
  return { kind: line.kind, title, value: line.value, other: "" }
}

export function replyChip(parsed: UIReply) {
  const { kind, value, other } = parsed
  switch (kind) {
    case "choice":
      return [value && tr("已选择：{0}", value), other && tr("其他：{0}", other)].filter(Boolean).join(" · ")
    case "form":
      return value ? tr("已提交：{0}", value) : tr("已提交")
    case "confirm":
      return value ? tr("已确认：{0}", value) : tr("已确认")
    case "cancel":
      return value ? tr("已取消：{0}", value) : tr("已取消")
  }
}
