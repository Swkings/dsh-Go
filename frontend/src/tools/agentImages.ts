import type { Image } from "../api"
import { tr } from "../i18n"
import { formats, readData } from "../promptFiles"

type Limits = {
  mediaTypes: string[]
  maxImageBytes: number
  maxMessageImageBytes: number
  maxImagesPerMessage: number
  maxImageDimension: number
  maxImagePixels: number
}

export type AgentImage = { mediaType: string; base64: string; name?: string }

// The host sends effective limits directly under capabilities.images.
export function agentImageLimits(value: unknown): Limits | undefined {
  const limits = value as Limits
  if (!Array.isArray(limits?.mediaTypes)) return
  const mediaTypes = limits.mediaTypes.filter(type => formats.includes(type))
  const { maxImageBytes, maxMessageImageBytes, maxImagesPerMessage, maxImageDimension, maxImagePixels } = limits
  const numbers = [maxImageBytes, maxMessageImageBytes, maxImagesPerMessage, maxImageDimension, maxImagePixels]
  if (mediaTypes.length && numbers.every(n => Number.isSafeInteger(n) && n > 0)) return { ...limits, mediaTypes }
}

const keepBytes = 360 * 1024

function source(image: Image) {
  const data = atob(image.data)
  const bytes = new Uint8Array(data.length)
  for (let i = 0; i < data.length; i++) bytes[i] = data.charCodeAt(i)
  return new Blob([bytes], { type: image.mediaType })
}

function encode(canvas: HTMLCanvasElement, type: string) {
  return new Promise<Blob>((resolve, reject) =>
    canvas.toBlob(blob => (blob?.size ? resolve(blob) : reject()), type, 0.82),
  )
}

function translucent(context: CanvasRenderingContext2D) {
  const { width, height } = context.canvas
  const pixels = context.getImageData(0, 0, width, height).data
  for (let i = 3; i < pixels.length; i += 4) if (pixels[i] !== 255) return true
  return false
}

async function shrink(original: Blob, side: number, types: string[]) {
  const image = await createImageBitmap(original)
  const canvas = document.createElement("canvas")
  try {
    const longest = Math.max(image.width, image.height)
    const fits = longest <= side && original.type !== "image/gif" && types.includes(original.type)
    if (fits && original.size <= keepBytes) return original
    const scale = Math.min(1, side / longest)
    canvas.width = Math.max(1, Math.round(image.width * scale))
    canvas.height = Math.max(1, Math.round(image.height * scale))
    const ctx = canvas.getContext("2d")!
    ctx.imageSmoothingQuality = "high"
    ctx.drawImage(image, 0, 0, canvas.width, canvas.height)
    const jpeg = types.includes("image/jpeg")
    if (types.includes("image/png") && (!jpeg || translucent(ctx))) {
      const png = await encode(canvas, "image/png")
      if (!jpeg || png.size <= 3 * keepBytes) return png
    }
    const encoded = await encode(canvas, jpeg ? "image/jpeg" : "image/webp")
    return fits && original.size <= encoded.size ? original : encoded
  } finally {
    image.close()
    canvas.width = canvas.height = 0
  }
}

// Match fitAgentImages: every picture gets the same byte share. When one
// exceeds it, start the whole group again from the originals at the next size.
export async function fitAgentImages(images: Image[], limits?: Limits): Promise<AgentImage[]> {
  if (!images.length) return []
  if (!limits) throw new Error(tr("当前 Agent 会话不支持此图片格式。"))
  if (images.length > limits.maxImagesPerMessage)
    throw new Error(tr("此会话每条消息最多发送 {0} 张图片。", limits.maxImagesPerMessage))
  const share = Math.min(limits.maxImageBytes, Math.floor(limits.maxMessageImageBytes / images.length))
  let side = Math.min(2048, limits.maxImageDimension, Math.floor(Math.sqrt(limits.maxImagePixels)))
  const originals: Blob[] = []
  while (true) {
    const result: AgentImage[] = []
    for (const [i, image] of images.entries()) {
      let fitted: Blob
      let base64: string
      try {
        const original = (originals[i] ??= source(image))
        fitted = await shrink(original, side, limits.mediaTypes)
        if (fitted.size > share) break
        base64 = fitted === original ? image.data : await readData(fitted)
      } catch {
        throw new Error(tr("无法读取图片，请检查图片是否损坏。"))
      }
      if (!limits.mediaTypes.includes(fitted.type)) throw new Error(tr("当前 Agent 会话不支持此图片格式。"))
      result.push({ mediaType: fitted.type, base64, ...(image.name.length <= 256 && { name: image.name }) })
    }
    if (result.length === images.length) return result
    if (side <= 512) throw new Error(tr("图片仍然过大，请缩小图片或减少张数后再发送。"))
    side = Math.max(512, Math.round(side * 0.75))
  }
}
