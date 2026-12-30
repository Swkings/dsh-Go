import {
  StageSharedDocument,
  ReleaseSharedDocument,
} from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { galleryPhoto } from "./gallery"
import { api, type Image } from "./api"
import { tr, translatedLabels } from "./i18n"
import { errorText } from "./ui"
import type { SendMode } from "./turnDelivery"

export const maxAttachments = 9
export const formats = ["image/png", "image/jpeg", "image/webp", "image/gif"]
export type DraftFile = File | { name: string; size: number; handle: string; type: string }
export interface PendingFile {
  file: DraftFile
  staged?: { connection: string; id: string; upload: string; receipt: string }
}

export function releasePendingFiles(files: PendingFile[]) {
  for (const { file } of files) if ("handle" in file) void ReleaseSharedDocument(file.handle).catch(() => {})
}

const MiB = 1024 * 1024
const failures = translatedLabels({
  "dsh/file-invalid": "无法读取所选文件，请检查文件是否仍可访问。",
  "dsh/file-unsupported": "当前会话不支持发送普通文件。",
  "dsh/file-too-large": "文件超出了当前主机的传输上限。",
  "dsh/file-rejected": "主机拒绝了文件，请检查文件和会话。",
  "dsh/file-unknown": "未能确认文件暂存结果。消息尚未发送，请核对后再试。",
  "session/attachment-invalid": "附件已失效或不被接受，请重新添加。",
  "session/inbox-busy": "会话正在处理另一项操作，请稍后重试。",
  "dsh/disconnected": "主机已断开，请重新连接。",
})

export function readData(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result).split(",")[1])
    reader.onerror = () => reject(new Error(tr("无法读取所选文件，请检查文件是否仍可访问。")))
    reader.readAsDataURL(blob)
  })
}

function imageKind(bytes: string) {
  if (bytes.startsWith("\x89PNG\r\n\x1a\n")) return "image/png"
  if (bytes.startsWith("\xff\xd8\xff")) return "image/jpeg"
  if (bytes.startsWith("GIF8")) return "image/gif"
  if (bytes.startsWith("RIFF") && bytes.slice(8, 12) === "WEBP") return "image/webp"
  return ""
}

export function attachmentBytes(images: Image[], files: PendingFile[]) {
  let size = files.reduce((sum, item) => sum + item.file.size, 0)
  for (const img of images)
    size += Math.floor((img.data.length * 3) / 4) - (img.data.endsWith("==") ? 2 : img.data.endsWith("=") ? 1 : 0)
  return size
}

// Use the original picker's byte and count budgets. Do not trust a file
// extension or browser MIME type when deciding what to render inline.
export async function addFiles(
  input: FileList | File[],
  images: Image[],
  files: PendingFile[],
  allowFiles: boolean,
  allowImages = true,
  selection?: { gallery: boolean; current: () => boolean },
) {
  let problem = ""
  let size = attachmentBytes(images, files)
  for (const file of Array.from(input)) {
    if (selection && !selection.current()) break
    try {
      if (images.length + files.length >= maxAttachments) throw new Error(tr("每条消息最多添加 9 个附件。"))
      if (!file.size) throw new Error(tr("无法发送空文件。"))
      if (file.size > 200 * MiB)
        throw new Error(tr("单张图片最大 20 MiB，单个文件最大 200 MiB，附件合计最大 400 MiB。"))
      const prefix = atob(await readData(file.slice(0, 12)))
      if (selection && !selection.current()) break
      const kind = imageKind(prefix)
      const photo =
        selection?.gallery && allowImages ? await galleryPhoto(file, prefix, kind, images.length + 1) : undefined
      const mediaType = photo?.bytes.type ?? kind
      const bytes = photo?.bytes ?? file
      if (!mediaType && !allowFiles) throw new Error(tr("仅支持 PNG、JPEG、WebP 和 GIF 图片"))
      if ((mediaType && bytes.size > 20 * MiB) || size + bytes.size > 400 * MiB)
        throw new Error(tr("单张图片最大 20 MiB，单个文件最大 200 MiB，附件合计最大 400 MiB。"))
      if (selection && !selection.current()) break
      if (mediaType && allowImages)
        images.push({ name: photo?.name ?? file.name, mediaType, data: await readData(bytes) })
      else files.push({ file })
      size += bytes.size
    } catch (e) {
      problem ||= errorText(e)
    }
  }
  return problem
}

async function stage(connection: string, id: string, upload: string, item: PendingFile) {
  // A successful enqueue consumes the receipt. Only an identical retry can
  // reuse it after a lost acknowledgement, never an edited message.
  if (item.staged?.connection === connection && item.staged.id === id && item.staged.upload === upload)
    return item.staged.receipt
  const { file } = item
  try {
    let receipt = ""
    if ("handle" in file) receipt = await StageSharedDocument(connection, id, file.handle)
    else
      for (let offset = 0; offset < file.size; offset += MiB) {
        const data = await readData(file.slice(offset, offset + MiB))
        receipt = await api.stagePromptFile(connection, id, {
          name: file.name,
          size: file.size,
          offset,
          data,
          upload,
        })
      }
    if (!receipt) throw new Error("dsh/file-unknown")
    item.staged = { connection, id, upload, receipt }
    return receipt
  } catch (e) {
    if (!("handle" in file)) await api.discardPromptFile(upload)
    throw e
  }
}

export async function sendFiles(
  connection: string,
  id: string,
  text: string,
  requestID: string,
  images: Image[],
  files: PendingFile[],
  turn?: { mode: SendMode; scope: string; current: () => boolean },
) {
  try {
    const receipts = []
    for (const [index, item] of files.entries())
      receipts.push(await stage(connection, id, requestID + "-" + index, item))
    if (turn) {
      if (!turn.current()) throw new Error(tr("已保留草稿，请返回对话后重新发送。"))
      return await api.sendDuringTurn(id, turn.scope, turn.mode, text, requestID, images, receipts)
    }
    await api.sendWithFiles(connection, id, text, requestID, images, receipts)
  } catch (e) {
    const code = errorText(e)
    throw new Error(failures[code] || code)
  }
}
