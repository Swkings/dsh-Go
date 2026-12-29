import type { Image } from "./api"
import { documentSelection, type SharedDocument } from "./sharedDocuments"
import { photoSelection } from "./sharedPhotos"
import type { Draft } from "./composer"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { attachmentBytes } from "./promptFiles"
import { button, el } from "./ui"

const maxInline = 20000
const privateText = () => tr("草稿可能含有凭据或私密链接，已停止导入。")

// Append only after restoration. A send without a receipt still owns its
// exact payload, so a new share cannot edit it or cause a retry.
export function mergeSharedText(draft: Draft, text: string, photos: Image[] = [], documents: File[] = []) {
  if (draft.sending || draft.loading || draft.requestID || draft.originalPrompt)
    return tr("请先处理当前输入框中的草稿。")
  if (maskSecrets(text) !== text) return privateText()
  const long = text.length > maxInline
  if (draft.files.length + draft.images.length + photos.length + documents.length + Number(long) > 9)
    return tr("每条消息最多添加 9 个附件。")
  const file = long ? new File([text], tr("分享的文字.txt"), { type: "text/plain" }) : undefined
  const additions = documents.map(file => ({ file }))
  if (
    attachmentBytes([...draft.images, ...photos], [...draft.files, ...additions]) + (file?.size ?? 0) >
    400 * 1024 * 1024
  )
    return tr("单张图片最大 20 MiB，单个文件最大 200 MiB，附件合计最大 400 MiB。")
  if (file) draft.files.push({ file })
  else if (text) {
    const before = draft.text.trimEnd()
    draft.text = before ? before + "\n\n" + text : text
  }
  draft.images.push(...photos)
  draft.files.push(...additions)
  return ""
}

export type AppendSharedText = (
  text: string,
  current: () => boolean,
  photos?: Image[],
  documents?: File[],
) => Promise<string>

export function reviewSharedText(
  body: HTMLElement,
  host: string,
  text: string,
  current: () => boolean,
  append: AppendSharedText,
  close: () => void,
  photos: Image[] = [],
  documents: SharedDocument[] = [],
) {
  const preview = el("textarea")
  preview.readOnly = true
  preview.rows = 7
  preview.spellcheck = false
  preview.value = text
  preview.setAttribute("aria-label", tr("分享的文字"))
  const apply = button(tr("追加到新对话草稿"), undefined, "primary")
  const issue = el("p", "problem")
  const row = el("div", "tool-row")
  const cancel = button(tr("取消"))
  cancel.onclick = close
  row.append(cancel, apply)
  body.classList.add("draft-import-preview")
  body.replaceChildren(el("strong", "", host))
  if (text) body.append(preview)
  const selection = photoSelection(body, photos, any => {
    apply.disabled = !text && !any
  })
  const files = documentSelection(body, documents, any => {
    apply.disabled = !any
  })
  if (documents.length) apply.disabled = true
  if (text.length > maxInline) body.append(el("p", "", tr("文字过长，将以 .txt 附件追加。")))
  body.append(issue, row)
  apply.onclick = async () => {
    if (!current() || apply.disabled) return
    apply.disabled = true
    selection.lock(true)
    files.lock(true)
    try {
      const problem = documents.length
        ? await append(text, current, [], files.selected())
        : photos.length
          ? await append(text, current, selection.selected())
          : await append(text, current)
      if (!current()) return
      if (!problem) return close()
      issue.textContent = problem
    } catch {
      issue.textContent = tr("无法添加分享的文字，请重新分享。")
    } finally {
      selection.lock(false)
      files.lock(false)
      apply.disabled = documents.length ? !files.selected().length : !text && !selection.selected().length
    }
  }
}
