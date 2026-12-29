// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_chart_model.dart and SDK parseChart. See THIRD_PARTY_NOTICES.md.
import { chart } from "./dshUIChart"
import { point } from "./dshUIChartCore"
import { emptyBlock } from "./dshUIDisplay"
import { invalid, text, type Data } from "./dshUIFields"
import { tr } from "./i18n"
import { el } from "./ui"

function label(value: unknown, limit: number, trim = false) {
  if (value == null || typeof value === "object") return ""
  const s = text(value, typeof value === "string" ? value.length : limit)
  const name = trim ? s.trim() : s
  return name.length <= limit ? name : name.slice(0, limit - 1).replace(/[\ud800-\udbff]$/, "") + "…"
}

// A plugin chart has one categorical axis. Never forward chat-only kinds,
// stacks, secondary axes or series overrides into the shared SVG renderer.
function pluginKind(raw: unknown) {
  switch (raw) {
    case "hbar":
    case "barh":
    case "horizontal":
    case "horizontalBar":
      return "hbar"
    case "line":
    case "spline":
      return "line"
    case "area":
      return "area"
    case "donut":
    case "pie":
    case "doughnut":
    case "ring":
      return "donut"
    default:
      return "bar"
  }
}

function seriesRows(node: Data): unknown[] {
  const rows = node.series ?? { values: node.values }
  if (!Array.isArray(rows) || rows.every(v => v == null || typeof v === "string" || typeof v === "number"))
    return [rows]
  return rows
}

export function pluginChart(node: Data): HTMLElement | undefined {
  if ([node.categories, node.series].some(value => Array.isArray(value) && !value.length)) return emptyBlock()
  if (!Array.isArray(node.categories)) return
  const kind = pluginKind(node.kind)
  const categories = node.categories.slice(0, 60).map(v => label(v, 40))
  const notes: string[] = []
  if (node.categories.length > 60) notes.push(tr("只显示前 {0} 个点", 60))

  const limit = kind === "donut" ? 1 : 6
  const series: { name: string; values: (number | null)[] }[] = []
  for (const row of seriesRows(node)) {
    if (!row || typeof row !== "object") continue
    const entry: Data = Array.isArray(row) ? { values: row } : (row as Data)
    const values = entry.values
    if (!Array.isArray(values)) continue
    if (series.length === limit) {
      notes.push(kind === "donut" ? tr("只画第一组数据") : tr("只显示前 {0} 组数据", limit))
      break
    }
    series.push({
      name: label(entry.name, 40),
      values: categories.map((_, i) => (typeof values[i] === "object" ? null : point(values[i]))),
    })
  }
  if (!series.length) return
  if (!series.some(row => row.values.some(n => n != null))) return emptyBlock()
  try {
    const figure = chart({
      kind,
      categories,
      series,
      unit: label(node.unit, 12, true),
      caption: node.caption == null ? undefined : label(node.caption, 200),
    })
    for (const note of notes) figure.append(el("small", "dsh-ui-incomplete", note))
    return figure
  } catch (error) {
    if (error !== invalid) throw error
  }
}
