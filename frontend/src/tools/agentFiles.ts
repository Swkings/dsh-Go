import { FileText } from "lucide"
import type { Draft } from "../composer"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { readData } from "../promptFiles"
import { button, el, errorText, icon } from "../ui"
import type { AgentTarget } from "./agentTarget"
import type { Frame } from "./agentTranscript"

const chunkSize = 2 * 1024 * 1024
const failures = translatedLabels({
  "agent-file/invalid": "主机拒绝了文件，请检查文件和会话。",
  "agent-file/stale": "Agent 会话连接已变更，请重新打开会话并核对消息。",
  "agent-file/busy": "会话正在处理另一项操作，请稍后重试。",
  "agent-file/refused": "主机拒绝了这条消息。请检查会话后重试。",
})

export function agentFiles(snapshot: Frame, { agent, peer }: AgentTarget) {
  const { key, instanceId, fileScope } = snapshot
  if (peer || snapshot.capabilities.fileUploads !== 1 || !fileScope || !instanceId) return

  const actions = el("div", "agent-file-actions")
  const cancel = button(tr("取消上传"))
  cancel.hidden = true
  const hint = el("small", "muted", tr("文件会保存到本机会话目录。取消上传不会删除已保存的文件。"))
  actions.append(hint, cancel)
  let disposed = false
  let checking = ""
  cancel.onclick = () => {
    cancel.disabled = true
  }

  async function send(draft: Draft, placement: string, images?: Frame[]) {
    const clientMessageId = draft.requestID
    const bound = { key, instanceId, fileScope, clientMessageId }
    let staged = false
    const valid = () => !disposed && !cancel.disabled && draft.requestID === clientMessageId
    cancel.disabled = false
    if (checking !== clientMessageId) {
      cancel.hidden = false
      try {
        for (const [index, { file }] of draft.files.entries()) {
          if ("handle" in file) throw new Error("agent-file/invalid")
          const { name, size } = file
          for (let offset = 0; offset < size; offset += chunkSize) {
            const data = await readData(file.slice(offset, offset + chunkSize))
            if (!valid()) throw new Error()
            staged = true
            const result = await agent("agent-file-stage", { ...bound, index, name, size, offset, data })
            const complete = offset + chunkSize >= size
            if (!valid() || result?.complete !== complete) throw new Error()
          }
        }
      } catch (error) {
        // Detach and disconnect clean up at the old socket. Never reopen a
        // channel just to discard a chunk belonging to a former attachment.
        const code = errorText(error)
        if (staged && !disposed && !(code in failures)) {
          const cleared = await agent("agent-file-cancel", bound).catch(() => undefined)
          if (cleared?.cancelled !== true)
            throw new Error(tr("未能确认文件暂存结果。消息尚未发送，请核对后再试。"))
        }
        if (!valid()) throw new Error(tr("已取消上传，消息尚未发送。"))
        throw new Error(failures[code] || tr("未能确认文件暂存结果。消息尚未发送，请核对后再试。"))
      } finally {
        cancel.hidden = true
      }
    }
    if (!valid()) throw new Error(tr("已取消上传，消息尚未发送。"))
    // An unchanged retry after an ambiguous delivery uses the host receipt.
    // It must not reopen files or send a second submission.
    checking = clientMessageId
    try {
      const result = await agent("agent-file-submit", {
        ...bound,
        placement,
        text: draft.text,
        count: draft.files.length,
        images,
      })
      if (result?.accepted !== true) throw new Error()
      checking = ""
    } catch (error) {
      const code = errorText(error)
      if (code === "agent-file/refused") draft.requestID = ""
      throw new Error(failures[code] || tr("主机未确认接收消息。请先核对会话，按原样重试可查询回执。"))
    }
  }
  return {
    actions,
    send,
    dispose() {
      disposed = true
    },
  }
}

// Match splitUploadedFiles. A transcript can name any path, but never gains
// permission to open or read it.
export function agentInput(node: HTMLElement, text: string) {
  const lines = text.split("\n")
  const names: string[] = []
  const prefix = "Attached file: "
  while (lines.at(-1)?.startsWith(prefix)) {
    const path = lines.pop()!.slice(prefix.length)
    names.push(path.split(/[\\/]/).at(-1)!)
  }
  if (lines.length) node.append(el("p", "plain", names.length ? lines.join("\n").trimEnd() : text))
  for (const name of names.reverse()) {
    const item = el("div", "file-preview")
    item.append(icon(FileText, 18), el("span", "", maskSecrets(name)))
    node.append(item)
  }
}
