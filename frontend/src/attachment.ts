import { File, Image as ImageIcon } from "lucide"
import { api, type Message } from "./api"
import { locale, tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { button, el, icon, modal } from "./ui"
import "./attachment.css"

type Attachment = NonNullable<Message["attachments"]>[number]
let active: HTMLDialogElement | undefined

export function attachmentName(ref: Attachment) {
  const name = ref.name?.trim()
  if (name && !/[\\/]/.test(name) && !/^(?:data|blob):/i.test(name)) return maskSecrets(name)
  return ref.kind === "image" ? tr("[图片]") : tr("[文件]")
}

export function closeAttachment() {
  active?.close()
}

async function preview(id: string, scope: string, seq: number, index: number, name: string) {
  closeAttachment()
  const dialog = modal(tr("预览图片 · {0}", name))
  active = dialog
  dialog.classList.add("attachment-preview")
  const stage = el("div", "attachment-stage", tr("正在加载"))
  stage.setAttribute("aria-live", "polite")
  const failed = () => {
    stage.classList.add("problem")
    stage.textContent = tr("无法读取或显示这张图片。")
  }
  dialog.append(stage)
  dialog.showModal()
  let pending: ReturnType<typeof api.previewAttachment> | undefined = api.previewAttachment(id, scope, seq, index)
  dialog.addEventListener(
    "close",
    () => {
      if (active === dialog) active = undefined
      void pending?.cancel()
      stage.replaceChildren()
    },
    { once: true },
  )
  try {
    const data = await pending
    if (active !== dialog || !dialog.open) return
    // The Go service verifies the raster signature. No Host URL is ever used as a source.
    if (!["image/png", "image/jpeg", "image/webp", "image/gif"].includes(data.mediaType)) return failed()
    const zoom = button("", undefined, "attachment-zoom")
    zoom.setAttribute("aria-label", tr("切换原始尺寸和适应窗口"))
    zoom.setAttribute("aria-pressed", "false")
    zoom.onclick = () => zoom.setAttribute("aria-pressed", String(zoom.classList.toggle("actual")))
    const image = el("img")
    image.alt = name
    image.onerror = failed
    image.src = "data:" + data.mediaType + ";base64," + data.data
    zoom.append(image)
    stage.replaceChildren(zoom)
  } catch {
    if (active === dialog && dialog.open) failed()
  } finally {
    pending = undefined
  }
}

export function renderAttachments(parent: HTMLElement, id: string, scope: string, message: Message) {
  if (!message.attachments?.length) return
  const group = el("div", "message-attachments")
  message.attachments.forEach((ref, index) => {
    const name = attachmentName(ref)
    const image = ref.kind === "image"
    const item = image && ref.attachmentId && scope ? button("") : el("span")
    item.className = "message-attachment"
    item.append(icon(image ? ImageIcon : File, 16), el("span", "truncate", name))
    const info = []
    if (ref.width && ref.height) info.push(ref.width + " × " + ref.height)
    if (ref.bytes) info.push(ref.bytes.toLocaleString(locale()) + " B")
    if (info.length) item.append(el("small", "", info.join(" · ")))
    if (item instanceof HTMLButtonElement) {
      item.title = tr("预览图片 · {0}", name)
      item.setAttribute("aria-label", item.title)
      item.onclick = () => preview(id, scope, message.seq, index, name)
    }
    group.append(item)
    if (ref.offloaded) group.append(el("small", "", tr("模型仅收到图片占位符。")))
  })
  parent.append(group)
}
