import { ReadSharedAttachment } from "../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Image } from "./api"
import { el } from "./ui"

export async function readSharedPhotos(id: string, count: number, current: () => boolean) {
  const photos: Image[] = []
  for (let i = 1; i <= count; i++) {
    const chunks: string[] = []
    while (current()) {
      const part = await ReadSharedAttachment(id)
      if (!part || !current()) throw new Error("share/stale")
      chunks.push(part.data)
      if (part.end) {
        const name = "image-" + i + (part.mediaType === "image/png" ? ".png" : ".jpg")
        photos.push({ name, mediaType: part.mediaType, data: chunks.join("") })
        break
      }
    }
  }
  return photos
}

export function photoSelection(body: HTMLElement, photos: Image[], changed: (any: boolean) => void) {
  const strip = el("div", "tool-row")
  const checks = photos.map(photo => {
    const choice = el("label")
    const check = el("input")
    check.type = "checkbox"
    check.checked = true
    check.onchange = () => changed(checks.some(check => check.checked))
    const thumbnail = el("img")
    thumbnail.width = 96
    thumbnail.height = 96
    thumbnail.style.objectFit = "contain"
    thumbnail.alt = photo.name
    thumbnail.src = "data:" + photo.mediaType + ";base64," + photo.data
    choice.append(check, thumbnail)
    strip.append(choice)
    return check
  })
  if (photos.length) body.append(strip)
  return {
    selected: () => photos.filter((_, i) => checks[i].checked),
    lock(active: boolean) {
      for (const check of checks) check.disabled = active
    },
  }
}
