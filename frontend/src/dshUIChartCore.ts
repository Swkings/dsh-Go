// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted the axes and stacks from dsh_ui_chart.dart and dsh_ui_chart_xy.dart for read-only SVG.
// See THIRD_PARTY_NOTICES.md.
import { tr } from "./i18n"
import { expandDetail } from "./dshUIDetail"
import { detailChart } from "./dshUIDetailChart"
import { copyGrid, type Grid } from "./dshUICsv"
import { el } from "./ui"
import { invalid, items, object, text, type Data } from "./dshUIFields"
export type Series = { name: string; values: (number | null)[]; line: boolean; right: boolean }

export function point(value: unknown) {
  if (typeof value === "string") {
    const n = value.trim().replace(/[,_]/g, "").replace(/%$/, "").trim()
    if (!n || /^0[xob]/i.test(n)) return null
    value = Number(n)
  }
  if (value && typeof value === "object") throw invalid
  return typeof value === "number" && Number.isFinite(value) ? value : null
}

export const barKind = (kind: unknown) => kind === "bar" || kind === "column" || kind === "columns"

export function readSeries(raw: Data, count: number, type: string): Series[] {
  let rows = raw.series ?? raw.values
  if (rows && !Array.isArray(rows)) rows = object(rows).item ?? [rows]
  if (Array.isArray(rows) && rows.every(value => value == null || typeof value !== "object")) rows = [rows]
  return items(rows, 6).map((item, index) => {
    const info: Data = Array.isArray(item) ? { values: item } : object(item)
    const kind = info.kind ?? info.type
    const right = info.axis === "right" || info.axis === "secondary" || info.axis === "y2"
    const line = type === "bar" && (kind === "line" || kind === "spline" || kind === "area")
    if (right && type !== "bar" && type !== "area" && type !== "line") throw invalid
    if (
      kind &&
      kind !== raw.kind &&
      !line &&
      !(barKind(kind) && (type === "bar" || type === "hbar")) &&
      kind !== type
    )
      throw invalid
    const values = items(info.values, count)
    return {
      right,
      line,
      name: text(info.name ?? "", 40).trim() || tr("第 {0} 组", index + 1),
      values: Array.from({ length: count }, (_, i) => point(values[i])),
    }
  })
}

export function svg<K extends keyof SVGElementTagNameMap>(tag: K, attrs: Record<string, string | number>) {
  const node = document.createElementNS("http://www.w3.org/2000/svg", tag)
  for (const [key, value] of Object.entries(attrs)) node.setAttribute(key, String(value))
  return node
}

export function legend(label: string, i: number) {
  const entry = el("span", "", label)
  const marker = el("i")
  marker.style.backgroundColor = color(i)
  entry.prepend(marker)
  return entry
}
export const color = (index: number) => "var(--series-" + index + ")"

// Keep bars on a zero baseline. Lines get 10% breathing room on either side,
// then the same 1, 2, 2.5, 5 tick spacing as the original chart.
export function ticks(values: number[], bars: boolean) {
  const low = Math.min(...values)
  const high = Math.max(...values)
  const pad = (high - low || Math.abs(high) || 1) * 0.1
  const start = bars ? Math.min(low, 0) : Math.max(low >= 0 ? 0 : -Infinity, low - pad)
  const end = bars ? Math.max(high, 0) : Math.min(high <= 0 ? 0 : Infinity, high + pad)
  if (start === end) return [0, 0.25, 0.5, 0.75, 1]
  const target = (end - start) / 4
  const magnitude = 10 ** Math.floor(Math.log10(target))
  const step = [1, 2, 2.5, 5, 10].map(n => n * magnitude).find(n => n >= target)
  if (!step || !Number.isFinite(step)) throw invalid
  const first = Math.floor(start / step)
  const last = Math.ceil(end / step)
  const points = Array.from({ length: last - first + 1 }, (_, i) => {
    const value = (first + i) * step
    const tidy = Number(value.toPrecision(12))
    return Math.abs(tidy - value) <= step * 1e-6 ? tidy : value
  })
  const span = points.at(-1)! - points[0]
  if (!(span > 0) || !Number.isFinite(span)) throw invalid
  return points
}

export function chartFigure(
  raw: Data,
  kind: string,
  title: string,
  content: Element[],
  table: () => HTMLTableElement,
  grid?: () => Grid,
) {
  const figure = el("figure", "dsh-ui-chart")
  figure.dataset.kind = kind
  figure.append(el("figcaption", "", title))
  const parts = raw.caption == null ? content : [...content, el("small", "", text(raw.caption))]
  if (kind !== "donut" && kind !== "gauge" && kind !== "plot") {
    figure.classList.add("dsh-ui-expandable")
    figure.append(expandDetail(title, () => detailChart(parts, table(), grid?.())))
  }
  figure.append(...parts)
  const details = el("details", "dsh-ui-chart-data")
  details.append(el("summary", "", tr("查看数据表")))
  // A restored snapshot sets open directly, without clicking the summary.
  details.ontoggle = () => {
    if (!details.open) return
    details.ontoggle = null
    details.append(table())
    if (grid) details.append(copyGrid(grid()))
  }
  figure.append(details)
  return figure
}

export function chartTable(title: string, columns: string[], rows: (number | string | null)[][]) {
  const table = el("table", "dsh-ui-table")
  table.tabIndex = 0
  table.setAttribute("aria-label", title)
  const header = table.createTHead().insertRow()
  for (const name of columns) {
    const th = el("th", "", name)
    th.scope = "col"
    header.append(th)
  }
  const body = table.createTBody()
  for (const data of rows) {
    const row = body.insertRow()
    const th = el("th", "", String(data[0] ?? "—"))
    th.scope = "row"
    row.append(th)
    for (const cell of data.slice(1))
      row.append(el("td", typeof cell === "string" ? "" : "numeric", String(cell ?? "—")))
  }
  return table
}

export function number(value: unknown) {
  const n = point(value)
  if (n == null) throw invalid
  return n
}

export function clamp(t: number) {
  if (!Number.isFinite(t)) throw invalid
  return Math.max(0, Math.min(1, t))
}
export function shortNumber(n: number) {
  const value = Number(n.toPrecision(12))
  return String(value).length > 7 ? n.toExponential(1) : String(value)
}
export function plotFrame(width: number, height: number) {
  const plot = svg("svg", { viewBox: "0 0 " + width + " " + height, "aria-hidden": "true" })
  plot.style.minWidth = width * 0.78 + "px"
  const scroll = el("div", "dsh-ui-plot")
  scroll.tabIndex = 0
  scroll.append(plot)
  return { scroll, plot }
}
export function plotText(x: number, y: number, value: string, align = "middle") {
  const t = svg("text", { x, y, "text-anchor": align })
  t.textContent = value
  return t
}

// The wire format is wall time. Zone suffixes do not shift dates on the chart.
const datePattern =
  /^\s*(\d{4})\s*[-/.年]\s*(\d{1,2})\s*[-/.月]\s*(\d{1,2})\s*日?(?:(?:\s+|T)(\d{1,2})[:：](\d{2})(?::(\d{2})(?:\.\d+)?)?)?\s*(?:Z|[+-]\d{2}:?\d{2})?\s*$/
export function chartTime(raw: unknown) {
  if (typeof raw !== "string") return null
  const m = datePattern.exec(raw)
  if (!m) return null
  const [year, month, date, hour, minute, second] = m.slice(1).map(v => Number(v || 0))
  const d = new Date(0)
  d.setUTCFullYear(year, month - 1, date)
  if (
    month < 1 ||
    month > 12 ||
    date < 1 ||
    d.getUTCDate() !== date ||
    hour > 24 ||
    minute > 59 ||
    second > 59 ||
    (hour === 24 && (minute || second))
  )
    return null
  const value = d.setUTCHours(hour, minute, second)
  return { value, timed: m[4] !== undefined }
}
