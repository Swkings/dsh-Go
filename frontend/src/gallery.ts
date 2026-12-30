import { System } from "@wailsio/runtime"
import { Camera, Files, Images } from "lucide"
import { tr } from "./i18n"
import { button, el, modal } from "./ui"
import "./gallery.css"

const icons = { gallery: Images, camera: Camera, original: Files }
type Source = keyof typeof icons

export function attachmentChoice(allowFiles: boolean, choose: (source: Source) => void) {
  const dialog = modal(allowFiles ? tr("添加图片或文件") : tr("添加图片"))
  dialog.className = "attachment-choice"
  const add = (source: Source, title: string, hint: string) => {
    const action = button("", icons[source])
    const label = el("span", "", title)
    label.append(el("small", "", hint))
    action.append(label)
    action.onclick = () => {
      if (!dialog.open) return
      dialog.close()
      choose(source)
    }
    dialog.append(action)
  }
  const photo = tr("生成最长边不超过 2560 像素的静态图片，移除原始元数据。")
  add("gallery", tr("相册"), photo)
  if (import.meta.env.MODE !== "ohos" && (window.dshCamera || System.IsIOS())) add("camera", tr("拍照"), photo)
  add("original", allowFiles ? tr("原文件") : tr("原图"), tr("保留所选文件的原始内容和元数据，可能包含拍摄地点。"))
  dialog.showModal()
  return dialog
}

// Accept only known raster signatures. A document with an image name must
// never fall back to an ordinary file, or keep its original metadata.
export async function galleryPhoto(file: File, prefix: string, mediaType: string, number: number) {
  const type = mediaType || (/^ftyp(heic|heix|hevc|hevx|mif1)$/.test(prefix.slice(4)) ? "image/heic" : "")
  try {
    if (!type) throw new Error()
    const image = await createImageBitmap(file.slice(0, file.size, type))
    const canvas = document.createElement("canvas")
    try {
      const scale = Math.min(1, 2560 / Math.max(image.width, image.height))
      canvas.width = Math.max(1, Math.round(image.width * scale))
      canvas.height = Math.max(1, Math.round(image.height * scale))
      const ctx = canvas.getContext("2d")!
      ctx.imageSmoothingQuality = "high"
      ctx.drawImage(image, 0, 0, canvas.width, canvas.height)
      const jpeg = type === "image/jpeg" || type === "image/heic"
      const output = jpeg ? "image/jpeg" : "image/png"
      const bytes = await new Promise<Blob>((resolve, reject) =>
        canvas.toBlob(blob => (blob?.size && blob.type === output ? resolve(blob) : reject()), output, 0.88),
      )
      return { bytes, name: "image-" + number + (jpeg ? ".jpg" : ".png") }
    } finally {
      image.close()
      canvas.width = canvas.height = 0
    }
  } catch {
    throw new Error(tr("无法处理这张图片，请选择其他图片或使用原文件。"))
  }
}
