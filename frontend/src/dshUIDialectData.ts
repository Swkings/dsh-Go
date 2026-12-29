// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_dialect_genui.dart. See THIRD_PARTY_NOTICES.md.
import { invalid, type Data } from "./dshUIFields"
import { record } from "./dshUILive"
import { maskSecrets } from "./privacy"
import { chart } from "./dshUIChart"

export const rows = (v: unknown): unknown[] => (Array.isArray(v) ? v : [])
export function str(v: unknown) {
  if (typeof v === "string" && v.trim()) return v
  if (Number.isFinite(v)) return String(v)
}

export function inline(s: string) {
  return s.replace(/\[([^\[\]\n]+)\]\([^)\s]+\)/g, "$1").replace(/==([^=\n]+)==/g, "$1")
}

function cell(value: unknown) {
  if (value == null || value === false) return ""
  if (value === true) return "✓"
  return typeof value === "string" ? inline(value) : (str(value) ?? "—")
}

// Match the plugin table's display limits. Redact before clipping so a
// partial credential cannot become a visible prefix in the grid or CSV.
function clipped(value: unknown, max: number) {
  const content = maskSecrets(cell(value))
  if (content.length <= max) return content
  const end = /[\ud800-\udbff]/.test(content[max - 2]) ? max - 2 : max - 1
  return content.slice(0, end) + "…"
}

export function tableData(raw: Data) {
  if (rows(raw.columns).length > 8 || rows(raw.rows).length > 50) throw invalid
  const columns = rows(raw.columns).map(v => clipped(v, 40))
  const types = rows(raw.types)
  const values = rows(raw.rows).flatMap((row, i) =>
    Array.isArray(row)
      ? [columns.map((_, j) => (types[j] === "index" ? String(i + 1) : clipped(row[j], 80)))]
      : [],
  )
  if (columns.length && values.length) return { columns, rows: values }
}

export function stepData(raw: Data) {
  const steps = rows(raw.steps ?? raw.items)
  const current = typeof raw.current === "number" ? Math.trunc(raw.current) : steps.length
  return steps.flatMap((step, i) => {
    const title = str(record(step) ? (step.title ?? step.label) : step)
    const desc = record(step) && str(step.desc)
    return title
      ? [
          {
            label: inline(title),
            detail: desc ? inline(desc) : undefined,
            status: i < current ? "done" : i === current ? "current" : "todo",
          },
        ]
      : []
  })
}

export function listData(raw: Data) {
  return rows(raw.items).flatMap(item => {
    if (typeof item === "string" && item.trim()) return [{ title: inline(item) }]
    if (!record(item)) return []
    const first = (...keys: string[]) => keys.map(key => str(item[key])).find(Boolean)
    const title = first("title", "label", "name")
    const desc = first("desc", "description", "content", "text", "body", "detail")
    const main = title ?? desc
    return main ? [{ title: inline(main), subtitle: title && desc ? inline(desc) : undefined }] : []
  })
}

export function keyData(raw: Data) {
  return rows(raw.pairs).flatMap(pair =>
    record(pair) && str(pair.key) ? [[str(pair.key), cell(pair.value)]] : [],
  )
}

// Keep first-seen category order across series. Missing data are gaps; no
// positional alignment or zero filling when the series have different labels.
export function dialectChart(raw: Data) {
  const input: Data[] = rows(raw.series)
    .filter(record)
    .filter(row => Array.isArray(row.data))
  if (!input.length) input.push({ data: raw.data })
  if (input.length > 6) throw invalid
  const seen = new Set<string>()
  const data = input.map(group => {
    const points = new Map<string, number | null>()
    for (const row of rows(group.data).filter(record)) {
      const name = str(row.label)
      if (!name || points.has(name)) continue
      seen.add(name)
      points.set(name, typeof row.value === "number" && Number.isFinite(row.value) ? row.value : null)
    }
    return { name: str(group.label), points }
  })
  const categories = Array.from(seen)
  const series = data.map(row => ({ name: row.name, values: categories.map(c => row.points.get(c) ?? null) }))
  if (!series.some(row => row.values.some(value => value != null))) return
  const kind = raw.kind === "line" || raw.kind === "donut" ? raw.kind : raw.horizontal === true ? "hbar" : "bar"
  return chart({ kind, categories, series })
}

export function diffData(raw: Data) {
  const lines = (value: unknown, prefix: string) =>
    typeof value === "string" && value
      ? value
          .replace(/\r?\n$|^\r$/, "")
          .split(/\r\n?|\n/)
          .map(line => prefix + line)
      : []
  return rows(raw.diffs)
    .filter(record)
    .map(d => ["--- " + (str(d.path) ?? ""), ...lines(d.oldText, "-"), ...lines(d.newText, "+")].join("\n"))
    .join("\n\n")
    .trimEnd()
}
