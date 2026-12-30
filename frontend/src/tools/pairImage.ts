import { System } from "@wailsio/runtime"
import { takePhoto } from "../camera"
import { tr } from "../i18n"
import { el, errorText } from "../ui"
import { action } from "./common"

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

// A camera result only fills the masked field. In particular it must never
// trigger the cloud file picker's network-backed identity check.
export function pairScanner(input: HTMLInputElement, status: HTMLElement, decode = readQRCode) {
  let request = 0
  let capture: HTMLInputElement | undefined
  function cancel() {
    request++
    capture?.remove()
    capture = undefined
    status.textContent = ""
  }
  input.addEventListener("input", cancel)
  async function read(file: File) {
    input.value = ""
    input.dispatchEvent(new Event("input"))
    const owner = request
    status.textContent = tr("正在本机识别配对码…")
    try {
      const text = await readPairImage(file, decode)
      if (owner !== request) return
      input.value = text
      input.dispatchEvent(new Event("input"))
    } catch (e) {
      if (owner === request) status.textContent = errorText(e)
    }
  }
  async function take() {
    cancel()
    const owner = request
    if (window.dshCamera) {
      try {
        const file = await takePhoto(window.dshCamera, 1)
        if (file && owner === request) await read(file)
      } catch {
        if (owner === request) status.textContent = tr("无法拍照，请检查系统相机或使用相册。")
      }
      return
    }
    // WKWebView needs a single-file image input with a user-initiated click.
    const picker = el("input")
    picker.type = "file"
    picker.accept = "image/*"
    picker.setAttribute("capture", "environment")
    picker.hidden = true
    picker.onchange = () => {
      const file = picker.files?.[0]
      picker.value = ""
      picker.remove()
      if (file && owner === request) void read(file)
    }
    picker.oncancel = () => {
      if (owner === request) cancel()
    }
    capture = picker
    input.after(picker)
    picker.click()
  }
  const enabled = import.meta.env.MODE !== "ohos" && (window.dshCamera || System.IsIOS())
  return { read, cancel, actions: enabled ? [action(tr("拍照识别"), take)] : [] }
}
