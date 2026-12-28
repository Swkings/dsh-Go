// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted the axes and stacks from dsh_ui_chart.dart and dsh_ui_chart_xy.dart for read-only SVG.
// See THIRD_PARTY_NOTICES.md.
import { tr } from "./i18n"
import { seriesGrid } from "./dshUICsv"
import { el } from "./ui"
import { invalid, items, text, type Data } from "./dshUIFields"
import "./dshUIChart.css"

import {
  barKind,
  chartTable,
  chartFigure,
  color,
  legend,
  readSeries,
  svg,
  type Series,
} from "./dshUIChartCore"
import { specialChart } from "./dshUIChartSpecial"

import { axes, stackBars, stacks } from "./dshUIChartAxes"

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

export function chart(raw: Data) {
  const kind = raw.kind ?? "bar"
  if (typeof kind !== "string") throw invalid
  const special = specialChart(kind, raw)
  if (special) return special
  const namedStack = [
    "stacked",
    "stackedBar",
    "stackedColumn",
    "stackedArea",
    "stackedHbar",
    "stackedHorizontal",
  ].includes(kind)
  const stacked = namedStack || raw.stacked === true || raw.stacked === "true"
  const type = chartType(kind)
  if (!type || (stacked && (type === "line" || type === "donut"))) throw invalid
  const categories = items(raw.categories, 60).map(name => text(name, 40))
  const series = readSeries(raw, categories.length, type)
  const drawn = type === "donut" ? [series[0]] : series
  if (!drawn.some(row => row.values.some(n => n != null))) throw invalid
  const unitRight = text(raw.unitRight ?? raw.rightUnit ?? "", 12)
  let unit = text(raw.unit ?? "", 12)
  if (series.every(row => row.right)) {
    series.forEach(row => (row.right = false))
    unit = unitRight || unit
  }
  const dual = series.some(row => row.right)
  const displayed = dual
    ? series.map(row => ({ ...row, name: row.name + " · " + (row.right ? tr("右轴") : tr("左轴")) }))
    : series
  const stack = stacked && series.filter(stacks).length > 1 ? stackBars(series, categories.length) : undefined
  const titles = {
    bar: series.some(row => row.line) ? tr("组合图") : stack ? tr("堆叠柱状图") : tr("柱状图"),
    line: tr("折线图"),
    hbar: stack ? tr("堆叠条形图") : tr("条形图"),
    area: stack ? tr("堆叠面积图") : tr("面积图"),
    donut: tr("环形图"),
  }
  const title = [
    titles[type],
    type === "donut" ? series[0].name : "",
    unit && dual ? tr("左轴") + " " + unit : unit,
    dual && unitRight ? tr("右轴") + " " + unitRight : "",
  ]
    .filter(Boolean)
    .join(" · ")
  return chartFigure(
    raw,
    type,
    title,
    type === "donut" ? donut(categories, series[0]) : axes(categories, displayed, type, stack),
    () => {
      const columns = displayed.map(({ name, values }) => ({ name, values }))
      if (stack) {
        const values = stack.totals.map(total => {
          if (total == null || Number.isInteger(total)) return total
          // Only tidy float noise like 0.1 + 0.2, preserving significant digits on large totals.
          const tidy = Number(total.toPrecision(12))
          return Math.abs(total - tidy) <= Number.EPSILON * Math.abs(total) ? tidy : total
        })
        columns.push({ name: tr("合计"), values })
      }
      return chartTable(
        title,
        [tr("分类"), ...columns.map(row => row.name)],
        categories.map((cat, i) => [cat, ...columns.map(row => row.values[i])]),
      )
    },
    () => seriesGrid(categories, series),
  )
}

function chartType(kind: string) {
  if (["pie", "donut", "ring", "doughnut"].includes(kind)) return "donut"
  if (["line", "spline"].includes(kind)) return "line"
  if (["area", "stackedArea"].includes(kind)) return "area"
  if (["hbar", "barh", "horizontal", "horizontalBar", "stackedHorizontal", "stackedHbar"].includes(kind))
    return "hbar"
  if (barKind(kind) || ["stacked", "stackedBar", "stackedColumn", "combo", "mixed"].includes(kind))
    return "bar"
}
