// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dshUiImageSize in dsh_ui_plugin_model.dart. See THIRD_PARTY_NOTICES.md.
import { text, type Data } from "./dshUIFields"
import { el } from "./ui"

// Read the dimensions before handing a compressed bitmap to the WebView.
// No origin, file path, SVG or arbitrary data URL goes into the DOM.
function size(format: string, b: string) {
  const byte = (i: number) => b.charCodeAt(i)
  const be = (i: number) => byte(i) * 256 + byte(i + 1)
  const le = (i: number) => byte(i) + byte(i + 1) * 256
  if (format === "png" && b.length >= 24 && b.startsWith("\x89PNG\r\n\x1a\n") && b.startsWith("IHDR", 12))
    return [be(16) * 65536 + be(18), be(20) * 65536 + be(22)]
  if (format === "gif" && b.length >= 10 && /^GIF8[79]a/.test(b)) return [le(6), le(8)]
  if ((format === "jpeg" || format === "jpg") && b.startsWith("\xff\xd8")) {
    for (let i = 2; i + 9 < b.length;) {
      if (byte(i) !== 255) return
      const marker = byte(i + 1)
      if (marker === 255) {
        i++
        continue
      }
      if (marker === 1 || (marker >= 0xd0 && marker <= 0xd8)) {
        i += 2
        continue
      }
      if (marker >= 0xc0 && marker <= 0xcf && ![0xc4, 0xc8, 0xcc].includes(marker)) return [be(i + 7), be(i + 5)]
      const length = be(i + 2)
      if (length < 2) return
      i += 2 + length
    }
  }
  if (format === "webp" && b.length >= 30 && b.startsWith("RIFF") && b.startsWith("WEBP", 8)) {
    if (b.startsWith("VP8 ", 12) && b.startsWith("\x9d\x01\x2a", 23)) return [le(26) & 16383, le(28) & 16383]
    if (b.startsWith("VP8L", 12) && byte(20) === 47)
      return [(le(21) & 16383) + 1, (((le(21) >>> 14) | (le(23) << 2)) & 16383) + 1]
    if (b.startsWith("VP8X", 12)) return [le(24) + byte(26) * 65536 + 1, le(27) + byte(29) * 65536 + 1]
  }
}

export function inlinePicture(raw: Data) {
  const match =
    typeof raw.src === "string" &&
    raw.src.match(/^data:image\/(png|gif|jpeg|jpg|webp);base64,([a-zA-Z0-9+/=\s]+)$/)
  if (!match) return
  let data: string
  try {
    data = atob(match[2])
  } catch {
    return
  }
  const dimensions = size(match[1], data)
  if (!dimensions) return
  const [w, h] = dimensions
  if (w <= 0 || h <= 0 || w > 4096 || h > 4096 || w * h > 4_000_000) return
  const figure = el("figure", "dsh-ui-picture")
  const image = el("img")
  image.alt = text(raw.alt ?? "")
  image.width = w
  image.height = h
  image.src = "data:image/" + (match[1] === "jpg" ? "jpeg" : match[1]) + ";base64," + match[2]
  figure.append(image)
  if (raw.caption != null) figure.append(el("figcaption", "", text(raw.caption)))
  return figure
}
