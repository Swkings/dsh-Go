// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Gauge and matrix conventions from dsh_ui_chart_model.dart. See THIRD_PARTY_NOTICES.md.
import { tr } from "./i18n"
import { el } from "./ui"
import { scatter, radar } from "./dshUIChartPoints"
import { funnel, waterfall } from "./dshUIChartFlow"
import { gantt } from "./dshUIChartGantt"
import { boxplot, candlestick } from "./dshUIChartMarkets"
import { invalid, items, object, text, type Data } from "./dshUIFields"
import {
  chartFigure,
  chartTable,
  clamp,
  number,
  plotFrame,
  plotText,
  point,
  shortNumber,
  svg,
} from "./dshUIChartCore"

export function specialChart(kind: string, raw: Data) {
  switch (kind) {
    case "gantt":
    case "timeline":
    case "schedule":
    case "roadmap":
      return gantt(raw)
    case "funnel":
      return funnel(raw)
    case "waterfall":
    case "bridge":
      return waterfall(raw)
    case "scatter":
    case "points":
    case "bubble":
      return scatter(raw)
    case "radar":
    case "spider":
      return radar(raw)
    case "gauge":
    case "dial":
    case "meter":
      return gauge(raw)
    case "heat":
    case "heatmap":
    case "calendar":
    case "matrix":
      return heatmap(raw)
    case "boxplot":
    case "box":
    case "boxPlot":
    case "whisker":
      return boxplot(raw)
    case "candlestick":
    case "candle":
    case "kline":
    case "ohlc":
      return candlestick(raw)
  }
}

function gaugeColor(value: unknown) {
  switch (value) {
    case "green":
    case "positive":
    case "success":
    case "good":
      return "var(--good)"
    case "red":
    case "bad":
    case "negative":
    case "danger":
    case "error":
      return "var(--danger)"
    case "orange":
    case "yellow":
    case "warning":
    case "caution":
    case "warn":
      return "var(--series-2)"
    case "blue":
    case "neutral":
    case "info":
      return "var(--accent)"
    default:
      throw invalid
  }
}

function gauge(raw: Data) {
  const value = number(raw.value ?? (Array.isArray(raw.values) ? raw.values[0] : null))
  let min = number(raw.min ?? 0)
  let max = number(raw.max ?? 100)
  if (raw.max == null && value > 100 && value > min) {
    const base = 10 ** Math.floor(Math.log10(value))
    max = [1, 2, 2.5, 5, 10].map(m => base * m).find(n => n >= value) ?? value
  }
  if (raw.max != null && min > max) [min, max] = [max, min]
  if (max <= min) max = min + Math.max(Math.abs(min), 1)
  if (!(max > min) || !Number.isFinite(max - min)) throw invalid
  const target = raw.target ?? raw.goal
  const name = text(raw.label ?? raw.name ?? "", 40)
  const title = [tr("仪表图"), name, text(raw.unit ?? "", 12)].filter(Boolean).join(" · ")
  const { scroll, plot } = plotFrame(300, 161)
  plot.style.maxWidth = "330px"
  const at = (n: number) => clamp((n - min) / (max - min))
  const polar = (n: number, radius: number) => [
    150 - radius * Math.cos(Math.PI * at(n)),
    125 - radius * Math.sin(Math.PI * at(n)),
  ]
  const arc = (a: number, b: number, color: string) => {
    if (at(a) >= at(b)) return
    plot.append(
      svg("path", {
        d: "M" + polar(a, 102).join(" ") + "A102 102 0 0 1 " + polar(b, 102).join(" "),
        stroke: color,
        "stroke-width": 19,
        fill: "none",
      }),
    )
  }
  arc(min, max, "var(--line)")
  const bands = raw.bands ?? raw.ranges
  if (bands != null && (!Array.isArray(bands) || bands.length)) {
    const marks = items(bands, 6)
      .map(raw => {
        const b = object(raw)
        return { end: number(b.to ?? b.max), color: gaugeColor(b.tone ?? b.color) }
      })
      .sort((a, b) => a.end - b.end)
    let previous = min
    for (const { end, color } of marks) {
      arc(previous, end, color)
      previous = end
    }
  } else arc(min, value, "var(--accent)")
  const marker = (n: number, color: string, width: number, depth: number) => {
    const [x1, y1] = polar(n, depth)
    const [x2, y2] = polar(n, 116)
    plot.append(
      svg("line", { x1, y1, x2, y2, stroke: color, "stroke-width": width, "stroke-linecap": "round" }),
    )
  }
  if (target != null) marker(number(target), "var(--muted)", 2, 91)
  marker(value, "var(--ink)", 4, 82)
  const display = plotText(150, 119, shortNumber(value))
  display.style.fontSize = "24px"
  display.style.fill = "var(--ink)"
  plot.append(plotText(48, 146, shortNumber(min)), plotText(252, 146, shortNumber(max)), display)
  const content: HTMLElement[] = [scroll]
  if (target != null) content.push(el("div", "muted", tr("目标") + " · " + String(number(target))))
  return chartFigure(raw, "gauge", title, content, () =>
    chartTable(
      title,
      [tr("数值"), tr("最小值"), tr("最大值"), tr("目标")],
      [[value, min, max, target == null ? null : number(target)]],
    ),
  )
}

function heatmap(raw: Data) {
  const xs = raw.x ?? raw.columns ?? raw.categories ?? []
  const ys = raw.y ?? raw.rows ?? []
  if (!Array.isArray(xs) || !Array.isArray(ys)) throw invalid
  const values = items(raw.values ?? raw.data ?? raw.matrix, 400)
  const grid: unknown[][] = []
  if (values.every(Array.isArray)) grid.push(...values)
  else {
    const columns = xs.length || values.length
    for (let i = 0; i < values.length; i += columns) grid.push(values.slice(i, i + columns))
  }
  const w = Math.max(xs.length, ...grid.map(r => r.length))
  const h = Math.max(ys.length, grid.length)
  if (!w || w > 60 || h > 31 || w * h > 400) throw invalid
  const cols = Array.from({ length: w }, (_, i) => text(xs[i] ?? String(i + 1), 24))
  const rows = Array.from({ length: h }, (_, i) => text(ys[i] ?? String(i + 1), 24))
  const data = rows.map((_, i) => cols.map((_, j) => point(grid[i]?.[j])))
  const nums = data.flat().filter(n => n != null)
  if (!nums.length) throw invalid
  let lo = number(raw.min ?? Math.min(...nums)),
    hi = number(raw.max ?? Math.max(...nums))
  if (raw.min == null && raw.max == null && lo < 0 && hi > 0) {
    hi = Math.max(-lo, hi)
    lo = -hi
  }
  if (hi <= lo) hi = lo + 1
  if (!(hi > lo) || !Number.isFinite(hi - lo)) throw invalid
  const title = [tr("热力图"), text(raw.unit ?? "", 12)].filter(Boolean).join(" · ")
  const table = () =>
    chartTable(
      title,
      [tr("分类"), ...cols],
      rows.map((label, i) => [label, ...data[i]]),
    )
  const visible = table()
  visible.classList.add("dsh-ui-heatmap")
  const shade = (n: number) => {
    const split = lo < 0 && hi > 0
    const t = clamp(split ? (n < 0 ? n / lo : n / hi) : (n - lo) / (hi - lo))
    const hue = split && n < 0 ? "var(--series-2)" : "var(--accent)"
    return "color-mix(in srgb," + hue + " " + (t * 42 + 3) + "%,var(--panel))"
  }
  data.forEach((row, i) =>
    row.forEach((n, j) => {
      if (n == null) return
      const cell = visible.tBodies[0].rows[i].cells[j + 1]
      cell.style.backgroundColor = shade(n)
      cell.title = [rows[i], cols[j], n].join(" · ")
    }),
  )
  const scale = el("div", "dsh-ui-heat-scale")
  const spectrum = el("i")
  const stops = [
    shade(lo),
    ...(lo < 0 && hi > 0 ? [shade(0) + " " + (-lo / (hi - lo)) * 100 + "%"] : []),
    shade(hi),
  ]
  spectrum.style.background = "linear-gradient(to right," + stops.join(",") + ")"
  scale.append(el("span", "", shortNumber(lo)), spectrum, el("span", "", shortNumber(hi)))
  return chartFigure(raw, "heatmap", title, [visible, scale], table, () => [
    ["", ...cols],
    ...rows.map((label, i) => [label, ...data[i]]),
  ])
}
