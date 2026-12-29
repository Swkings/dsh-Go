// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from DshUiPlainText and dsh_ui_plugin_styles_model.dart. See THIRD_PARTY_NOTICES.md.
import { text, type Data } from "./dshUIFields"
import { record } from "./dshUILive"
import { color, pair, styleText, tint, type Shades } from "./dshUIStyle"
import { el } from "./ui"

type RichBudget = { remaining: number; truncated: boolean }

// Never use the Markdown renderer here. Links and images have no destination.
function plain(body: HTMLElement, value: string) {
  const inline = /\*\*(.+?)\*\*|\x60([^\x60\n]+)\x60|!\[([^\]\n]*)\]\([^)\n]*\)|\[([^\]\n]+)\]\([^)\n]*\)/g
  let start = 0
  for (const m of value.matchAll(inline)) {
    body.append(value.slice(start, m.index))
    if (m[1]) body.append(el("strong", "", m[1]))
    else if (m[2]) body.append(el("span", "dsh-plugin-code", m[2]))
    else body.append(m[3] ?? m[4])
    start = m.index + m[0].length
  }
  body.append(value.slice(start))
}

function clip(value: string, room: number) {
  return value.length <= room ? value : value.slice(0, room).replace(/[\ud800-\udbff]$/, "") + "…"
}

function toneColor(tone: unknown) {
  if (tone === "good" || tone === "success" || tone === "positive") return "green"
  if (tone === "warning" || tone === "warn" || tone === "caution") return "amber"
  if (tone === "bad" || tone === "danger" || tone === "error" || tone === "negative") return "red"
  if (tone === "info" || tone === "note") return "blue"
}

export function pluginTypography(node: Data, accent: unknown) {
  const style = record(node.style) ? node.style : {}
  const metric = node.type === "metric"
  return {
    size: metric ? "title" : "body",
    weight: metric ? "semibold" : "regular",
    ...style,
    mono: false,
    color: color(style.color, accent) == null ? toneColor(node.tone) : style.color,
  }
}

export function pluginText(node: Data, accent: unknown, background: Shades | undefined, budget: RichBudget) {
  // v2 spans must still have a text fallback for v1 readers.
  const fallback = text(node.text, Infinity)
  const body = el("div", "dsh-ui-rich")
  const style = pluginTypography(node, accent)
  if (background && node.type === "text" && Array.isArray(node.spans)) {
    // The host limits bound strings. Formatted numbers and booleans also
    // count against the text budget once converted for display.
    let room = 2000
    for (const [index, span] of node.spans.entries()) {
      if (index >= 32 || !budget.remaining || !room) {
        budget.truncated = true
        break
      }
      if (!record(span) || span.text == null || typeof span.text === "object") continue
      const original = text(span.text, Infinity)
      const value = clip(original, room)
      if (original.length > room) budget.truncated = true
      room -= Math.min(room, original.length)
      budget.remaining--
      const highlight = color(span.background, accent)
      const fill = highlight == null ? undefined : tint(highlight)
      const spec = {
        color: color(span.color, accent) == null ? style.color : span.color,
        weight: span.weight,
        mono: span.mono,
      }
      const part = styleText(el("span", "", value), spec, accent, fill ?? background)
      if (fill) part.style.backgroundColor = pair(...fill)
      body.append(part)
    }
  }
  if (!body.childElementCount) plain(body, clip(fallback, 2000))
  if (node.tone === "muted" || node.tone === "secondary") body.classList.add("muted")
  return background ? styleText(body, style, accent, background) : body
}
