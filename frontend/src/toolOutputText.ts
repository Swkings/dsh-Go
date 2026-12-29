// SPDX-FileCopyrightText: 2026 CikeSeven
// SPDX-License-Identifier: MIT
// See THIRD_PARTY_NOTICES.md.

import { maskSecrets } from "./privacy"

// OSC titles and hyperlinks are never rendered. Only numeric SGR attributes
// can affect text, with no terminal, HTML or URL interpretation.
const escape = /\x1b\][^\x07\x1b]*(?:\x07|\x1b\\|$)|\x1b\[[0-?]*[ -/]*[@-~]/g
const palette = [
  "var(--ink)",
  "var(--danger)",
  "var(--good)",
  "#b88117",
  "var(--accent)",
  "#b657bc",
  "#1494a5",
  "var(--muted)",
  "var(--muted)",
  "#e8585b",
  "#31aa61",
  "#d79911",
  "#578aeb",
  "#d268d9",
  "#19adc4",
  "var(--ink)",
]
function color(n: number) {
  if (n < 16) return palette[n]
  if (n < 232) {
    const level = (n: number) => (n ? 55 + 40 * n : 0)
    const i = n - 16
    return "rgb(" + [Math.floor(i / 36), Math.floor(i / 6) % 6, i % 6].map(level).join(",") + ")"
  }
  if (n < 256) {
    const gray = 8 + (n - 232) * 10
    return "rgb(" + [gray, gray, gray].join(",") + ")"
  }
}

type Style = {
  color?: string
  backgroundColor?: string
  fontWeight?: string
  fontStyle?: string
  textDecoration?: string
}
function apply(style: Style, params: string) {
  const codes = params.split(";").map(Number)
  for (let i = 0; i < codes.length; i++) {
    const n = codes[i]
    if (!n) style = {}
    else if (n === 1 || n === 22) style.fontWeight = n === 1 ? "bold" : ""
    else if (n === 3 || n === 23) style.fontStyle = n === 3 ? "italic" : ""
    else if (n === 4 || n === 24) style.textDecoration = n === 4 ? "underline" : ""
    else if (n === 39) style.color = ""
    else if (n === 49) style.backgroundColor = ""
    else if (n >= 30 && n <= 37) style.color = palette[n - 30]
    else if (n >= 90 && n <= 97) style.color = palette[n - 90 + 8]
    else if (n >= 40 && n <= 47) style.backgroundColor = palette[n - 40]
    else if (n >= 100 && n <= 107) style.backgroundColor = palette[n - 100 + 8]
    else if (n === 38 || n === 48) {
      const mode = codes[++i]
      let rgb
      if (mode === 5) rgb = color(codes[++i])
      if (mode === 2) {
        const components = codes.slice(i + 1, i + 4)
        if (components.length === 3 && components.every(n => n <= 255))
          rgb = "rgb(" + components.join(",") + ")"
        i += 3
      }
      if (rgb) style[n === 38 ? "color" : "backgroundColor"] = rgb
    }
  }
  return style
}

type Change = { at: number; style: Style }
export function prepareOutput(raw: string) {
  const changes: Change[] = []
  let style: Style = {},
    skipped = 0
  const plain = raw.replace(escape, (code: string, offset: number) => {
    const at = offset - skipped
    skipped += code.length
    // Limit parsing, not the text. A runaway CSI parameter list is not a color.
    if (code.length <= 4096 && /^\x1b\[[0-9;]*m$/.test(code)) {
      style = apply(style, code.slice(2, -1))
      const previous = changes.at(-1)
      if (previous?.at === at) changes.pop()
      const last = changes.at(-1)?.style
      if (
        last &&
        last.color === style.color &&
        last.backgroundColor === style.backgroundColor &&
        last.fontWeight === style.fontWeight &&
        last.fontStyle === style.fontStyle &&
        last.textDecoration === style.textDecoration
      )
        return ""
      changes.push({ at, style: { ...style } })
    }
    return ""
  })
  // A credential can straddle a color change. Mask the joined text before
  // clipping or copying, and discard character offsets changed by redaction.
  const text = maskSecrets(plain)
  return { text, changes: text === plain ? changes : [] }
}

export function outputSlice({ text, changes }: ReturnType<typeof prepareOutput>, start: number, end: number) {
  const fragment = document.createDocumentFragment()
  let lo = 0,
    hi = changes.length
  while (lo < hi) {
    const mid = (lo + hi) >>> 1
    if (changes[mid].at <= start) lo = mid + 1
    else hi = mid
  }
  // Begin at the last style still in effect, even deep in a single long line.
  for (let i = lo; start < end; i++) {
    const stop = Math.min(end, changes[i]?.at ?? end)
    const value = text.slice(start, stop)
    if (!i) fragment.append(value)
    else {
      const span = document.createElement("span")
      Object.assign(span.style, changes[i - 1].style)
      span.textContent = value
      fragment.append(span)
    }
    start = stop
  }
  return fragment
}
