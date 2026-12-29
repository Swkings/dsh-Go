import { ReadSharedAttachment } from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { el } from "./ui"

export interface SharedDocument {
  file: File
  text: string
}

// Keep the original UTF-8 bytes, including a BOM and CRLF, separate from
// the normalized text a browser displays in a readonly textarea.
export async function readSharedDocuments(id: string, count: number, current: () => boolean) {
  const docs: SharedDocument[] = []
  for (let i = 0; i < count; i++) {
    const chunks: BlobPart[] = []
    const decoder = new TextDecoder("utf-8", { fatal: true })
    let text = ""
    while (current()) {
      const part = await ReadSharedAttachment(id)
      if (!part?.name || !current()) throw new Error("share/stale")
      const raw = atob(part.data)
      const bytes = new Uint8Array(raw.length)
      for (let j = 0; j < raw.length; j++) bytes[j] = raw.charCodeAt(j)
      chunks.push(bytes)
      text += decoder.decode(bytes, { stream: !part.end })
      if (part.end) {
        if (maskSecrets(text) !== text || maskSecrets(part.name) !== part.name) throw new Error("share/private")
        docs.push({ file: new File(chunks, part.name, { type: part.mediaType }), text })
        break
      }
    }
  }
  return docs
}

export function documentSelection(body: HTMLElement, docs: SharedDocument[], changed: (any: boolean) => void) {
  if (docs.length) body.append(el("p", "", tr("展开查看原文，勾选要追加的文档。发送时会上传原文件和文件名。")))
  const checks = docs.map(({ file, text }) => {
    const row = el("div", "tool-row")
    const check = el("input")
    check.type = "checkbox"
    check.setAttribute("aria-label", file.name)
    check.onchange = () => changed(checks.some(item => item.checked))
    const details = el("details")
    details.style.flex = "1"
    details.style.minWidth = "0"
    details.style.overflowWrap = "anywhere"
    details.append(el("summary", "", file.name + " · " + file.size + " B"))
    const preview = el("textarea")
    preview.readOnly = true
    preview.rows = 7
    preview.spellcheck = false
    preview.setAttribute("aria-label", file.name)
    details.ontoggle = () => {
      preview.value = details.open ? text : ""
    }
    details.append(preview)
    row.append(check, details)
    body.append(row)
    return check
  })
  return {
    selected: () => docs.filter((_, i) => checks[i].checked).map(d => d.file),
    lock(active: boolean) {
      for (const check of checks) check.disabled = active
    },
  }
}
