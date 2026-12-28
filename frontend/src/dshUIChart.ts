// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted the axes and stacks from dsh_ui_chart.dart and dsh_ui_chart_xy.dart for read-only SVG.
// See THIRD_PARTY_NOTICES.md.
import { tr } from "./i18n"
import { el } from "./ui"
import { invalid, items, object, text, type Data } from "./dshUIFields"
import "./dshUIChart.css"

type Series = { name: string; values: (number | null)[] }

function point(value: unknown) {
  if (typeof value === "string") {
    const n = value.trim().replace(/[,_]/g, "").replace(/%$/, "").trim()
    if (!n || /^0[xob]/i.test(n)) return null
    value = Number(n)
  }
  if (value && typeof value === "object") throw invalid
  return typeof value === "number" && Number.isFinite(value) ? value : null
}

const barKind = (kind: unknown) => kind === "bar" || kind === "column" || kind === "columns"

function readSeries(raw: Data, count: number, stacked: boolean): Series[] {
  let rows = raw.series ?? raw.values
  if (rows && !Array.isArray(rows)) rows = object(rows).item ?? [rows]
  if (Array.isArray(rows) && rows.every(value => value == null || typeof value !== "object")) rows = [rows]
  return items(rows, 6).map((item, index) => {
    const info: Data = Array.isArray(item) ? { values: item } : object(item)
    const kind = info.kind ?? info.type
    if (
      info.axis === "right" ||
      info.axis === "secondary" ||
      info.axis === "y2" ||
      (kind && kind !== raw.kind && !(stacked && barKind(kind)))
    )
      throw invalid
    const values = items(info.values, count)
    return {
      name: text(info.name ?? "", 40).trim() || tr("第 {0} 组", index + 1),
      values: Array.from({ length: count }, (_, i) => point(values[i])),
    }
  })
}

function svg<K extends keyof SVGElementTagNameMap>(tag: K, attrs: Record<string, string | number>) {
  const node = document.createElementNS("http://www.w3.org/2000/svg", tag)
  for (const [key, value] of Object.entries(attrs)) node.setAttribute(key, String(value))
  return node
}

function legend(label: string, i: number) {
  const entry = el("span", "", label)
  const marker = el("i")
  marker.style.backgroundColor = color(i)
  entry.prepend(marker)
  return entry
}
const color = (index: number) => "var(--series-" + index + ")"

// Keep bars on a zero baseline. Lines get 10% breathing room on either side,
// then the same 1, 2, 2.5, 5 tick spacing as the original chart.
function ticks(values: number[], bars: boolean) {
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

// Each sign grows away from zero. The net total belongs in the table,
// never in the axis range: a loss must not shorten a positive stack.
function stackBars(series: Series[], count: number) {
  const up = Array<number>(count).fill(0)
  const down = Array<number>(count).fill(0)
  const totals = Array<number | null>(count).fill(null)
  const bases = series.map(row =>
    row.values.map((value, i) => {
      if (value == null) return 0
      const side = value < 0 ? down : up
      const from = side[i]
      side[i] += value
      if (!Number.isFinite(side[i])) throw invalid
      totals[i] = (totals[i] ?? 0) + value
      return from
    }),
  )
  return { bases, range: [...up, ...down], totals }
}

function cartesian(categories: string[], series: Series[], bars: boolean, stack?: ReturnType<typeof stackBars>) {
  const axis = ticks(stack?.range ?? series.flatMap(row => row.values).filter(v => v != null), bars)
  const lo = axis[0],
    hi = axis.at(-1)!
  const y = (v: number) => 12 + 152 * ((hi - v) / (hi - lo))
  const slots = stack ? 1 : series.length
  const span = Math.max(288, categories.length * (bars ? slots * 9 + 12 : 21))
  const step = span / categories.length
  const x = (i: number) => 60 + (i + 0.5) * step
  const plot = svg("svg", { viewBox: "0 0 " + (span + 72) + " 198", "aria-hidden": "true" })
  plot.style.minWidth = (span + 72) * 0.84 + "px"
  for (const mark of axis) {
    const label = svg("text", { x: 53, y: y(mark) + 4, "text-anchor": "end" })
    label.textContent = String(mark).length > 7 ? mark.toExponential(1) : String(mark)
    plot.append(
      label,
      svg("line", {
        x1: 60,
        x2: 60 + span,
        y1: y(mark),
        y2: y(mark),
        stroke: mark === 0 ? "var(--muted)" : "var(--line)",
      }),
    )
  }
  const stride = Math.ceil(58 / step)
  categories.forEach((name, i) => {
    if (i % stride) return
    const label = svg("text", { x: x(i), y: 185, "text-anchor": "middle" })
    const chars = [...name]
    label.textContent = chars.length > 4 ? chars.slice(0, 3).join("") + "…" : name
    plot.append(label)
  })
  series.forEach((row, j) => {
    const width = (step * 0.75) / slots
    const fill = color(j)
    let path = ""
    row.values.forEach((value, i) => {
      if (value == null) return
      const px = x(i)
      if (bars) {
        const from = stack?.bases[j][i] ?? 0
        const bottom = y(from)
        const top = y(from + value)
        const size = stack ? Math.min(width - 2, 28) : width - 2
        plot.append(
          svg("rect", {
            x: stack ? px - size / 2 : px - step * 0.375 + j * width + 1,
            y: Math.min(top, bottom),
            width: size,
            height: Math.abs(bottom - top),
            rx: stack ? 0 : 2,
            fill,
          }),
        )
      } else {
        const py = y(value)
        path += (row.values[i - 1] == null ? "M" : "L") + px + " " + py
        plot.append(svg("circle", { cx: px, cy: py, r: 3, fill }))
      }
    })
    if (path) plot.append(svg("path", { d: path, fill: "none", stroke: fill, "stroke-width": 2 }))
  })
  const scroll = el("div", "dsh-ui-plot")
  scroll.tabIndex = 0
  scroll.append(plot)
  const keys = el("div", "dsh-ui-legend")
  series.forEach((row, i) => keys.append(legend(row.name, i)))
  return [scroll, keys]
}

function donut(categories: string[], first: Series) {
  const slices = categories.map((label, i) => ({ label, value: first.values[i] }))
  const positive = (value: number | null) => Math.max(0, value ?? 0)
  if (slices.length > 6) {
    const rest = slices.splice(5)
    slices.push({ label: tr("其他"), value: rest.reduce((sum, item) => sum + positive(item.value), 0) })
  }
  const total = slices.reduce((sum, item) => sum + positive(item.value), 0)
  if (!Number.isFinite(total)) throw invalid
  const group = el("div", "dsh-ui-donut")
  const ring = el("div", "dsh-ui-ring")
  const plot = svg("svg", { viewBox: "0 0 120 120", "aria-hidden": "true" })
  const track = { cx: 60, cy: 60, r: 49, fill: "none", "stroke-width": 19 }
  plot.append(svg("circle", { ...track, stroke: "var(--line)" }))
  const keys = el("div", "dsh-ui-legend")
  const length = 2 * Math.PI * track.r
  let offset = 0
  slices.forEach(({ label, value }, i) => {
    const entry = legend(label, i)
    entry.append(el("strong", "", String(value ?? "—")))
    keys.append(entry)
    if (value == null || value <= 0) return
    const arc = (value / total) * length
    plot.append(
      svg("circle", {
        ...track,
        stroke: color(i),
        "stroke-dasharray": arc + " " + length,
        "stroke-dashoffset": -offset,
        transform: "rotate(-90 60 60)",
      }),
    )
    offset += arc
  })
  const center = el("div")
  center.append(el("strong", "", String(Number(total.toPrecision(12)))), el("small", "", tr("合计")))
  ring.append(plot, center)
  group.append(ring, keys)
  return [group]
}

function dataTable(categories: string[], series: Series[], title: string) {
  const table = el("table", "dsh-ui-table")
  table.setAttribute("aria-label", title)
  table.tabIndex = 0
  const header = table.createTHead().insertRow()
  for (const label of [tr("分类"), ...series.map(row => row.name)]) {
    const th = el("th", "", label)
    th.scope = "col"
    header.append(th)
  }
  const body = table.createTBody()
  categories.forEach((name, i) => {
    const row = body.insertRow()
    const th = el("th", "", name)
    th.scope = "row"
    row.append(th)
    for (const entry of series) row.append(el("td", "numeric", String(entry.values[i] ?? "—")))
  })
  return table
}

export function chart(raw: Data) {
  const kind = raw.kind ?? "bar"
  if (typeof kind !== "string") throw invalid
  const namedStack = ["stacked", "stackedBar", "stackedColumn"].includes(kind)
  const stacked = namedStack || raw.stacked === true || raw.stacked === "true"
  const type = ["pie", "donut", "ring", "doughnut"].includes(kind)
    ? "donut"
    : ["line", "spline"].includes(kind)
      ? "line"
      : barKind(kind) || namedStack
        ? "bar"
        : null
  if (!type || (stacked && type !== "bar")) throw invalid
  const categories = items(raw.categories, 60).map(name => text(name, 40))
  const series = readSeries(raw, categories.length, stacked)
  const drawn = type === "donut" ? [series[0]] : series
  if (!drawn.some(row => row.values.some(n => n != null))) throw invalid
  const stack = stacked && series.length > 1 ? stackBars(series, categories.length) : undefined
  const title = [
    stack ? tr("堆叠柱状图") : type === "bar" ? tr("柱状图") : type === "line" ? tr("折线图") : tr("环形图"),
    type === "donut" ? series[0].name : "",
    text(raw.unit ?? "", 12),
  ]
    .filter(Boolean)
    .join(" · ")
  const figure = el("figure", "dsh-ui-chart")
  figure.dataset.kind = type
  figure.append(
    el("figcaption", "", title),
    ...(type === "donut" ? donut(categories, series[0]) : cartesian(categories, series, type === "bar", stack)),
  )
  if (raw.caption != null) figure.append(el("small", "", text(raw.caption)))
  const details = el("details", "dsh-ui-chart-data")
  details.append(el("summary", "", tr("查看数据表")))
  // A restored snapshot sets open directly, without clicking the summary.
  details.ontoggle = () => {
    if (!details.open) return
    details.ontoggle = null
    const columns = [...series]
    if (stack) {
      const values = stack.totals.map(total => {
        if (total == null || Number.isInteger(total)) return total
        // Only tidy float noise like 0.1 + 0.2, preserving significant digits on large totals.
        const tidy = Number(total.toPrecision(12))
        return Math.abs(total - tidy) <= Number.EPSILON * Math.abs(total) ? tidy : total
      })
      columns.push({ name: tr("合计"), values })
    }
    details.append(dataTable(categories, columns, title))
  }
  figure.append(details)
  return figure
}
