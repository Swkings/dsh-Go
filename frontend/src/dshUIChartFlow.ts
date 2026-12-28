// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Labelled stages and cumulative bars from dsh_ui_chart_model.dart. See THIRD_PARTY_NOTICES.md.
import { tr } from "./i18n"
import { invalid, items, object, text, type Data } from "./dshUIFields"
import {
  chartFigure,
  chartTable,
  color,
  plotFrame,
  plotText,
  point,
  shortNumber,
  svg,
  ticks,
} from "./dshUIChartCore"

const flag = (v: unknown) => v === true || v === "true"

function stages(raw: Data, fall: boolean) {
  const keys = fall ? ["steps", "items", "data", "stages"] : ["stages", "steps", "data", "items"]
  const source = keys.map(k => raw[k]).find(v => Array.isArray(v) && v.length)
  let entries: unknown = source
  if (!source) {
    const series = raw.series
    const values =
      raw.values ??
      (Array.isArray(series) && series[0] && typeof series[0] === "object"
        ? object(series[0]).values
        : series)
    const categories = raw.categories
    if (!Array.isArray(values) || !Array.isArray(categories)) throw invalid
    entries = values.map((v, i) => [categories[i], v])
  }
  const rows = items(entries, fall ? 40 : 12).map((item, i) => {
    const stage: Data = Array.isArray(item)
      ? { label: item[0], value: item[1] }
      : item && typeof item === "object"
        ? object(item)
        : { value: item }
    const name = text(stage.label ?? stage.name ?? stage.stage ?? stage.step ?? String(i + 1), 40)
    const value = point(stage.value ?? stage.amount ?? stage.count)
    const total = fall && (flag(stage.total) || flag(stage.isTotal) || stage.type === "total")
    return { name, value, total }
  })
  if (rows.every(({ value }) => value == null)) throw invalid
  return rows
}

export function truncate(value: string, n: number) {
  const chars = [...value]
  return chars.length > n ? chars.slice(0, n - 1).join("") + "…" : value
}

export function funnel(raw: Data) {
  const rows = stages(raw, false)
  const title = [tr("漏斗图"), text(raw.unit ?? "", 12)].filter(Boolean).join(" · ")
  const values = rows.map(({ value }) => (value == null ? null : Math.max(0, value)))
  const largest = Math.max(...values.map(n => n ?? 0)) || 1
  const { plot, scroll } = plotFrame(422, 36 * rows.length)
  const conversions = values.map((n, i) => {
    const before = values[i - 1]
    if (n == null || !before) return null
    const pct = (n / before) * 100
    return Number.isFinite(pct) ? Number(pct.toFixed(2)) + "%" : null
  })
  rows.forEach(({ name }, i) => {
    const value = values[i]
    const width = ((value ?? 0) / largest) * 182
    const y = i * 36
    plot.append(
      plotText(96, y + 22, truncate(name, 7), "end"),
      plotText(301, y + 22, value == null ? "—" : shortNumber(value), "start"),
    )
    const rate = conversions[i]
    if (rate) plot.append(plotText(420, y + 22, rate, "end"))
    if (!width) return
    const bar = svg("rect", { x: 198 - width / 2, y: y + 3, width, height: 30, fill: color(i % 6), rx: 3 })
    const detail = svg("title", {})
    detail.textContent = name + " · " + value
    bar.append(detail)
    plot.append(bar)
  })
  return chartFigure(raw, "funnel", title, [scroll], () =>
    chartTable(
      title,
      [tr("分类"), tr("数值"), tr("上一步转化率")],
      rows.map(({ name }, i) => [name, values[i], conversions[i]]),
    ),
  )
}

export function waterfall(raw: Data) {
  const rows = stages(raw, true)
  const title = [tr("瀑布图"), text(raw.unit ?? "", 12)].filter(Boolean).join(" · ")
  let level = 0
  const bars = rows.map(({ total, value }) => {
    const start = total ? 0 : level
    level = total ? (value ?? level) : level + (value ?? 0)
    if (!Number.isFinite(level)) throw invalid
    return { start, end: level }
  })
  const scale = ticks(
    bars.map(b => b.end),
    true,
  )
  const max = scale.at(-1)!
  const y = (n: number) => 14 + 159 * ((max - n) / (max - scale[0]))
  const span = Math.max(306, rows.length * 64)
  const gap = span / rows.length
  const x = (i: number) => 62 + gap * (i + 0.5)
  const half = Math.min(28, gap * 0.32)
  const { plot, scroll } = plotFrame(span + 72, 203)
  for (const n of scale)
    plot.append(
      svg("line", {
        x1: 62,
        x2: 62 + span,
        y1: y(n),
        y2: y(n),
        stroke: n === 0 ? "var(--muted)" : "var(--line)",
      }),
      plotText(54, y(n) + 4, shortNumber(n), "end"),
    )
  bars.forEach(({ start, end }, i) => {
    const { name, total } = rows[i]
    const top = y(Math.max(start, end))
    const fill = total ? "var(--accent)" : end < start ? "var(--danger)" : "var(--good)"
    const bar = svg("rect", {
      x: x(i) - half,
      y: top,
      width: 2 * half,
      height: Math.abs(y(start) - y(end)),
      fill,
      rx: 2,
    })
    const detail = svg("title", {})
    detail.textContent = name + " · " + start + " → " + end
    bar.append(detail)
    plot.append(bar, plotText(x(i), 192, truncate(name, 4)))
    if (i + 1 < bars.length && (!rows[i + 1].total || bars[i + 1].end === end))
      plot.append(
        svg("line", {
          x1: x(i) + half,
          x2: x(i + 1) - half,
          y1: y(end),
          y2: y(end),
          stroke: "var(--muted)",
          "stroke-dasharray": "3 2",
        }),
      )
  })
  return chartFigure(raw, "waterfall", title, [scroll], () =>
    chartTable(
      title,
      [tr("分类"), tr("变动"), tr("累计")],
      rows.map(({ name, total, value }, i) => [name, total ? tr("合计") : value, bars[i].end]),
    ),
  )
}
