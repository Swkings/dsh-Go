// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_plugin_model.dart and dsh_ui_plugin_figures.dart. See THIRD_PARTY_NOTICES.md.
import { tr } from "./i18n"
import { copyButton, el, icon } from "./ui"
import { listIcon } from "./dshUIListIcons"
import { invalid, items, object, text, type Data } from "./dshUIFields"
import { point, svg } from "./dshUIChartCore"
import { record } from "./dshUILive"
import { spacing, styleText, type Shades } from "./dshUIStyle"
import "./dshUIDisplay.css"

export function tone(value: unknown) {
  switch (value) {
    case "good":
    case "success":
    case "positive":
    case "tip":
      return "good"
    case "warn":
    case "warning":
    case "caution":
      return "warn"
    case "bad":
    case "danger":
    case "error":
    case "negative":
      return "bad"
    case "muted":
    case "secondary":
      return "muted"
    default:
      return "info"
  }
}

function trend(raw: unknown) {
  if (
    !Array.isArray(raw) ||
    raw.length < 2 ||
    raw.length > 30 ||
    !raw.every(v => v === null || Number.isFinite(v))
  )
    return
  const data = raw.filter(v => v !== null) as number[]
  if (data.length < 2) return
  const lo = Math.min(...data),
    hi = Math.max(...data)
  // Scale before subtracting if the values straddle both finite extremes.
  const scale = Number.isFinite(hi - lo) ? 1 : 2
  const line = svg("svg", { viewBox: "0 0 160 24", preserveAspectRatio: "none", "aria-hidden": "true" })
  let path = "",
    x = 0,
    y = 0
  raw.forEach((v, i) => {
    if (v === null) return
    x = 2 + (156 * i) / (raw.length - 1)
    y = lo === hi ? 12 : 22 - 20 * ((v / scale - lo / scale) / (hi / scale - lo / scale))
    path += (raw[i - 1] == null ? "M" : "L") + x + " " + y
  })
  line.append(
    svg("path", {
      d: path,
      fill: "none",
      stroke: "currentColor",
      "stroke-width": 1.5,
      "stroke-linejoin": "round",
      "vector-effect": "non-scaling-stroke",
    }),
    svg("circle", { cx: x, cy: y, r: 2, fill: "currentColor" }),
  )
  return line
}

function progress(node: Data) {
  if (!Object.hasOwn(node, "value")) throw invalid
  const value = point(node.value),
    max = point(node.max)
  const fraction = value == null ? null : Math.min(1, Math.max(0, value / (max && max > 0 ? max : 100)))
  const shown = node.caption != null ? text(node.caption, 40) : fraction == null ? "—" : text(fraction * 100) + "%"
  const row = el("div", "dsh-ui-progress")
  const label = text(node.label ?? "")
  if (label) row.append(el("span", "", label))
  const graph = el("div", node.shape === "ring" ? "dsh-ui-progress-ring" : "dsh-ui-bar")
  graph.dataset.tone = tone(node.tone)
  if (node.shape === "ring") {
    const ring = svg("svg", { viewBox: "0 0 64 64", fill: "none", "stroke-width": 6, "aria-hidden": "true" })
    const attrs = { cx: 32, cy: 32, r: 29 }
    ring.append(svg("circle", { ...attrs, stroke: "var(--line)" }))
    if (fraction)
      ring.append(
        svg("circle", {
          ...attrs,
          stroke: "currentColor",
          pathLength: 100,
          "stroke-dasharray": fraction * 100 + " 100",
          transform: "rotate(-90 32 32)",
        }),
      )
    graph.append(ring)
  } else {
    const track = el("div")
    const bar = el("div")
    bar.style.width = (fraction ?? 0) * 100 + "%"
    track.append(bar)
    graph.append(track)
  }
  graph.append(el("span", "", shown))
  row.append(graph)
  return row
}

export function emptyBlock() {
  return el("small", "dsh-ui-empty muted", tr("暂无数据"))
}

function list(node: Data) {
  if (Array.isArray(node.items) && !node.items.length) return emptyBlock()
  const lines = el("ul", "dsh-ui-list")
  const entries = items(node.items, 50).map(object)
  const withIcons = entries.some(item => item.icon != null)
  for (const item of entries) {
    const line = el("li")
    if (withIcons) {
      const slot = el("span", "dsh-ui-item-icon")
      if (item.icon != null) slot.append(icon(listIcon(item.icon), 20))
      line.append(slot)
    }
    const label = el("span", "dsh-ui-item-title", text(item.title))
    if (item.subtitle != null) label.append(el("small", "muted", text(item.subtitle)))
    if (item.tone) line.dataset.tone = tone(item.tone)
    line.append(label)
    if (item.trailing != null) line.append(el("span", "", text(item.trailing, 40)))
    lines.append(line)
  }
  return lines
}

function keyValue(node: Data) {
  const rows = record(node.items) ? Object.entries(node.items) : node.items
  if (Array.isArray(rows) && !rows.length) return emptyBlock()
  const dl = el("dl", "dsh-ui-pairs")
  for (const raw of items(rows, 24)) {
    const entry: Data = Array.isArray(raw) ? { label: raw[0], value: raw[1] } : object(raw)
    const value = el("dd", "", text(entry.value ?? ""))
    if (entry.tone) value.dataset.tone = tone(entry.tone)
    dl.append(el("dt", "muted", text(entry.label ?? entry.name, 80)), value)
  }
  return dl
}

export function displayBlock(node: Data, accent?: unknown, styled = true, background?: Shades) {
  switch (node.type) {
    case "metric": {
      const value = typeof node.value === "boolean" ? (node.value ? tr("是") : tr("否")) : text(node.value)
      const metric = el("div", "dsh-ui-metric")
      const number = styleText(el("strong", "", value), styled ? node.style : undefined, accent, background)
      if (background) metric.style.textAlign = number.style.textAlign
      if (node.tone) number.dataset.tone = tone(node.tone)
      metric.append(el("small", "", text(node.label)), number)
      const spark = styled && trend(node.trend)
      if (spark) {
        spark.dataset.tone = tone(node.tone)
        metric.append(spark)
      }
      if (node.caption != null) metric.append(el("small", "", text(node.caption)))
      return metric
    }
    case "progress":
      return progress(node)
    case "list":
      return list(node)
    case "keyValue":
      return keyValue(node)
    case "badge":
    case "tag": {
      const badge = el("span", "dsh-ui-badge", text(node.text))
      badge.dataset.tone = tone(node.tone)
      return badge
    }
    case "codeBlock": {
      const code = text(node.code, 8000)
      const box = el("div")
      const pre = el("pre")
      if (node.language != null) box.append(el("small", "muted", text(node.language, 32)))
      pre.append(
        copyButton(() => code),
        el("code", "", code),
      )
      box.append(pre)
      return box
    }
    case "divider":
      return el("hr", "dsh-ui-divider")
    case "spacer": {
      const spacer = el("div")
      spacer.style.height = (spacing(node.size) ?? 12) + "px"
      return spacer
    }
    default:
      throw invalid
  }
}
