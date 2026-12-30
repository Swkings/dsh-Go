import { tr } from "../i18n"
import { el } from "../ui"

export async function readQRCode(pixels: ImageData) {
  const { default: jsQR } = await import("jsqr")
  const result = jsQR(pixels.data, pixels.width, pixels.height)
  if (!result?.data) throw new Error(tr("图片中没有 DSH Go 配对码。"))
  return result.data
}

export async function readPairImage(file: File, decode = readQRCode) {
  const image = await createImageBitmap(file)
  try {
    const canvas = el("canvas")
    canvas.width = image.width
    canvas.height = image.height
    const ctx = canvas.getContext("2d")!
    ctx.drawImage(image, 0, 0)
    return await decode(ctx.getImageData(0, 0, image.width, image.height))
  } finally {
    image.close()
  }
}
