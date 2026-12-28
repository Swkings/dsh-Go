// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_chart_boxplot.dart and dsh_ui_chart_candle.dart. See THIRD_PARTY_NOTICES.md.
import { tr } from "./i18n"
import { el } from "./ui"
import { text, type Data } from "./dshUIFields"
import {
  chartFigure,
  chartTable,
  clamp,
  color,
  plotFrame,
  plotText,
  shortNumber,
  svg,
  ticks,
} from "./dshUIChartCore"
import { boxes, candles, shortTimes } from "./dshUIChartMarketData"

// A wide plot scrolls by category. The bottom volume band never shares a
// numerical axis with prices, even when the two have similar magnitudes.
function frame(names: string[], values: number[], slot: number, horizontal: boolean, volume = false) {
  const extent = Math.max(...values.map(Math.abs))
  const scale = extent > 1e300 || (extent > 0 && extent < 1e-290) ? extent : 1
  const marks = ticks(
    values.map(v => v / scale),
    false,
  )
  const labels = marks.map(n => shortNumber(n * scale))
  if (new Set(labels).size < labels.length) marks.forEach((n, i) => (labels[i] = String(n * scale)))
  const tickWidth = Math.max(48, ...labels.map(t => 8 * t.length))
  const span = horizontal
    ? Math.max(289, (tickWidth + 10) * (marks.length - 1))
    : Math.max(300, slot * names.length)
  const step = horizontal ? 38 : span / names.length
  const left = horizontal ? Math.max(88, tickWidth / 2 + 5) : tickWidth + 12
  const bottom = horizontal ? 12 + step * names.length : 202
  const end = volume ? 152 : bottom
  const at = (value: number) => {
    const fraction = clamp((value / scale - marks[0]) / (marks.at(-1)! - marks[0]))
    return horizontal ? left + span * fraction : end - (end - 12) * fraction
  }
  const { scroll, plot } = plotFrame(left + span + (horizontal ? tickWidth / 2 + 5 : 50), bottom + 30)
  if (volume)
    plot.append(
      svg("line", { x1: left, x2: left + span, y1: 159, y2: 159, stroke: "var(--line)" }),
      plotText(left - 8, 187, tr("成交量"), "end"),
    )
  for (const [i, mark] of marks.entries()) {
    const value = mark * scale
    if (!Number.isFinite(value)) continue
    const p = at(value)
    const stroke = mark === 0 ? "var(--muted)" : "var(--line)"
    plot.append(
      horizontal
        ? svg("line", { x1: p, x2: p, y1: 12, y2: bottom, stroke })
        : svg("line", { x1: left, x2: left + span, y1: p, y2: p, stroke }),
      horizontal ? plotText(p, bottom + 20, labels[i]) : plotText(left - 8, p + 4, labels[i], "end"),
    )
  }
  const stride = Math.ceil(Math.min(96, Math.max(30, ...names.map(name => [...name].length * 9 + 8))) / step)
  function mark(i: number, tooltip: string) {
    const mid = (horizontal ? 12 : left) + step * (i + 0.5)
    const chars = [...names[i]]
    const max = horizontal ? 6 : /[^\x00-\x7f]/.test(names[i]) ? 7 : 12
    const name = chars.length <= max ? names[i] : chars.slice(0, max - 1).join("") + "…"
    if (horizontal) plot.append(plotText(left - 9, mid + 4, name, "end"))
    else if (i % stride === 0) plot.append(plotText(mid, bottom + 20, name))
    // Swap local axes for a horizontal box, leaving text upright.
    const group = svg("g", {
      transform: horizontal ? "matrix(0 1 1 0 0 " + mid + ")" : "translate(" + mid + " 0)",
    })
    const title = svg("title", {})
    title.textContent = tooltip
    group.append(title)
    plot.append(group)
    return group
  }
  return { scroll, step, at, mark }
}

function note(value: string) {
  return el("small", "muted", value)
}
function contentFor(scroll: HTMLElement, skipped: boolean) {
  const content = [scroll]
  if (skipped) content.push(note(tr("图中已略过无效数据。")))
  return content
}

export function boxplot(raw: Data) {
  const { result: rows, skipped } = boxes(raw)
  const horizontal =
    raw.horizontal === true ||
    raw.horizontal === "true" ||
    raw.orientation === "horizontal" ||
    raw.direction === "horizontal"
  const title = [tr("箱线图"), text(raw.unit ?? "", 12)].filter(Boolean).join(" · ")
  const columns = [
    tr("分类"),
    tr("下须"),
    tr("下四分位"),
    tr("中位数"),
    tr("上四分位"),
    tr("上须"),
    tr("异常值个数"),
    tr("异常值"),
    tr("样本数"),
    tr("样本值"),
  ]
  const { scroll, at, step, mark } = frame(
    rows.map(b => b.label),
    rows.flatMap(b => [...b.five, ...b.outliers]),
    44,
    horizontal,
  )
  const half = Math.min(step / 4, 20),
    stroke = color(0)
  rows.forEach(({ five, label, outliers, values }, i) => {
    const group = mark(
      i,
      [
        label,
        ...five.map((v, j) => columns[j + 1] + " " + v),
        columns[6] + " " + outliers.length,
        values && columns[8] + " " + values.length,
      ]
        .filter(Boolean)
        .join(" · "),
    )
    const [min, q1, median, q3, max] = five.map(at)
    const line = (x1: number, y1: number, x2: number, y2: number, width = 1.3) =>
      group.append(svg("line", { x1, y1, x2, y2, stroke, "stroke-width": width }))
    line(0, min, 0, q1)
    line(0, max, 0, q3)
    for (const y of [min, max]) line(-half / 2, y, half / 2, y)
    group.append(
      svg("rect", {
        x: -half,
        y: Math.min(q1, q3),
        width: 2 * half,
        height: Math.abs(q1 - q3),
        rx: 3,
        stroke,
        fill: stroke,
        "fill-opacity": 0.19,
      }),
    )
    line(-half, median, half, median, 2.5)
    for (const outlier of outliers.slice(0, 200))
      group.append(svg("circle", { cx: 0, cy: at(outlier), r: 2.5, stroke, fill: "none" }))
  })
  const content = contentFor(scroll, skipped)
  if (rows.some(b => b.five.some((v, i) => v !== b.source[i])))
    content.push(note(tr("图中五数已排序，表格保留原始顺序。")))
  if (rows.some(b => b.outliers.length > 200)) content.push(note(tr("每组最多绘制 200 个异常值，表格列出全部。")))
  return chartFigure(raw, "boxplot", title, content, () =>
    chartTable(
      title,
      columns,
      rows.map(b => [
        b.label,
        ...b.source,
        b.outliers.length,
        b.outliers.join(", ") || null,
        b.values?.length ?? null,
        b.values?.join(", ") ?? null,
      ]),
    ),
  )
}

function change(close: number, base: number) {
  const delta = 100 * ((close - base) / Math.abs(base))
  if (!Number.isFinite(delta)) return "—"
  const n = Math.abs(delta)
  const value =
    n >= 1e15 ? n.toExponential(1) : Number(n.toFixed(n >= 100 ? 0 : n >= 10 ? 1 : 2)).toLocaleString("en")
  return (delta < 0 ? "−" : delta > 0 ? "+" : "") + value + "%"
}

export function candlestick(raw: Data) {
  const { result: rows, skipped } = candles(raw)
  const title = [tr("K 线图"), text(raw.unit ?? "", 12)].filter(Boolean).join(" · ")
  const hasVolume = rows.some(c => c.volume != null)
  const columns = [
    tr("时间"),
    tr("开盘"),
    tr("最高"),
    tr("最低"),
    tr("收盘"),
    tr("涨跌幅"),
    ...(hasVolume ? [tr("成交量")] : []),
  ]
  const volume = Math.max(0, ...rows.map(c => c.volume ?? 0))
  const { scroll, at, step, mark } = frame(
    shortTimes(rows.map(c => c.label)),
    rows.flatMap(c => [c.high, c.low]),
    15,
    false,
    volume > 0,
  )
  const width = Math.min(14, step * 0.64)
  const green = (raw.rise ?? raw.up) === "green"
  const up = green ? "var(--good)" : "var(--danger)",
    down = green ? "var(--danger)" : "var(--good)"
  const keys = el("div", "dsh-ui-legend")
  const key = (name: string, fill: string) => {
    const label = el("span", "", name),
      swatch = el("i")
    swatch.style.backgroundColor = fill
    label.prepend(swatch)
    keys.append(label)
  }
  key(tr("上涨"), up)
  key(tr("下跌"), down)
  if (rows.some(c => c.open === c.close)) key(tr("平盘"), "var(--muted)")
  const table = rows.map((c, i) => {
    const delta = change(c.close, rows[i - 1]?.close ?? c.open)
    const fill = c.close === c.open ? "var(--muted)" : c.close > c.open ? up : down
    const tooltip = [
      c.open,
      c.high,
      c.low,
      c.close,
      delta,
      ...(c.volume != null && c.volume >= 0 ? [c.volume] : []),
    ]
    const group = mark(i, [c.label, ...tooltip.map((v, j) => columns[j + 1] + " " + v)].join(" · "))
    const top = at(Math.max(c.open, c.close))
    group.append(
      svg("line", { x1: 0, x2: 0, y1: at(c.high), y2: at(c.low), stroke: fill }),
      svg("rect", {
        x: -width / 2,
        y: top,
        width,
        height: Math.max(1, at(Math.min(c.open, c.close)) - top),
        fill,
      }),
    )
    if (c.volume != null && c.volume > 0) {
      const height = 38 * (c.volume / volume)
      group.append(svg("rect", { x: -width / 2, y: 202 - height, width, height, fill, "fill-opacity": 0.36 }))
    }
    return [c.label, c.open, c.h, c.l, c.close, delta, ...(hasVolume ? [c.volume] : [])]
  })
  const content = [keys, ...contentFor(scroll, skipped)]
  if (rows.some(c => c.high !== c.h || c.low !== c.l))
    content.push(note(tr("图中高低价已扩至包含开盘和收盘价，表格保留原值。")))
  return chartFigure(raw, "candlestick", title, content, () => chartTable(title, columns, table))
}
