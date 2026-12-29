// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted the axes and stacks from dsh_ui_chart.dart and dsh_ui_chart_xy.dart for read-only SVG.
// See THIRD_PARTY_NOTICES.md.
import { el } from "./ui"
import { areaBands } from "./dshUIChartAreas"
import { invalid } from "./dshUIFields"
import { color, legend, plotText, shortNumber, svg, ticks, type Series } from "./dshUIChartCore"

export function stacks(row: Series) {
  return !row.right && !row.line
}

// Each sign grows away from zero. The net total belongs in the table,
// never in the axis range: a loss must not shorten a positive stack.
export function stackBars(series: Series[], count: number) {
  const up = Array<number>(count).fill(0)
  const down = Array<number>(count).fill(0)
  const totals = Array<number | null>(count).fill(null)
  const bases = series.map(row =>
    row.values.map((value, i) => {
      if (value == null || !stacks(row)) return 0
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

type Stack = ReturnType<typeof stackBars>
type Scale = (value: number) => number

function alignedTicks(values: number[], count: number, zero: boolean) {
  let lo = Math.min(...values),
    hi = Math.max(...values)
  if (zero) {
    lo = Math.min(0, lo)
    hi = Math.max(0, hi)
  } else {
    const pad = (hi - lo) * 0.1 || Math.abs(hi) * 0.1 || 1
    lo -= pad
    hi += pad
  }
  if (hi === lo) hi = lo + 1
  const target = (hi - lo) / (count - 1)
  const base = 10 ** Math.floor(Math.log10(target))
  if (!base || !Number.isFinite(base)) throw invalid
  for (const m of [1, 2, 2.5, 5, 10, 20, 25, 50, 100]) {
    const step = m * base
    if (step < target * (1 - 1e-12) || !Number.isFinite(step)) continue
    const start = Math.floor(lo / step + 1e-9) * step
    if (start + step * (count - 1) >= hi - step * 1e-9 && Number.isFinite(start + step * (count - 1)))
      return Array.from({ length: count }, (_, i) => start + i * step)
  }
  throw invalid
}

function domain(series: Series[], stack?: Stack) {
  const left = stack ? [...stack.range] : []
  const right: number[] = []
  for (const row of series) {
    if (stack && stacks(row)) continue
    const values = row.right ? right : left
    for (const n of row.values) if (n != null) values.push(n)
  }
  return { left, right }
}
function clipped(label: string, max: number) {
  const chars = [...label]
  return chars.length <= max ? label : chars.slice(0, max - 1).join("") + "…"
}

function horizontal(categories: string[], series: Series[], axis: number[], stack?: Stack) {
  const lo = axis[0],
    hi = axis.at(-1)!
  const x = (value: number) => 104 + 306 * ((value - lo) / (hi - lo))
  const slots = stack ? 1 : series.length
  const height = Math.max(30, slots * 12 + 10)
  const bottom = categories.length * height + 6
  const plot = svg("svg", { viewBox: "0 0 444 " + (bottom + 28), "aria-hidden": "true" })
  plot.style.minWidth = "344px"
  for (const n of axis) {
    plot.append(
      svg("line", {
        x1: x(n),
        x2: x(n),
        y1: 6,
        y2: bottom,
        stroke: n === 0 ? "var(--muted)" : "var(--line)",
      }),
      plotText(x(n), bottom + 17, shortNumber(n)),
    )
  }
  const bar = (height - 10) / slots
  categories.forEach((name, i) => {
    const top = 6 + i * height
    plot.append(plotText(96, top + height / 2 + 4, clipped(name, 7), "end"))
    series.forEach((row, j) => {
      const n = row.values[i]
      if (n == null) return
      const from = stack?.bases[j][i] ?? 0
      const a = x(from),
        b = x(from + n)
      plot.append(
        svg("rect", {
          "data-row": i,
          x: Math.min(a, b),
          y: top + 5 + (stack ? 0 : j * bar),
          width: Math.abs(a - b),
          height: bar - (stack ? 0 : 1),
          rx: stack ? 0 : 2,
          fill: color(j),
        }),
      )
    })
  })
  return plot
}

export function axes(categories: string[], series: Series[], type: string, stack?: Stack) {
  const { left, right } = domain(series, stack)
  if (!left.length) throw invalid
  const axis = ticks(left, type !== "line")
  const scroll = el("div", "dsh-ui-plot")
  scroll.tabIndex = 0
  const keys = el("div", "dsh-ui-legend")
  series.forEach((row, i) => keys.append(legend(row.name, i)))
  if (type === "hbar") {
    scroll.append(horizontal(categories, series, axis, stack))
    return [scroll, keys]
  }
  const rightZero = type === "area" || (type === "bar" && series.some(s => s.right && !s.line))
  const other = right.length ? alignedTicks(right, axis.length, rightZero) : undefined
  const scale = (ticks: number[]): Scale => {
    const max = ticks.at(-1)!,
      span = max - ticks[0]
    if (!Number.isFinite(span) || !(span > 0)) throw invalid
    return v => 12 + 152 * ((max - v) / span)
  }
  const y = scale(axis)
  const y2 = other ? scale(other) : y
  const slot = (s: Series) => (stacks(s) && stack ? stack : s)
  const bars = type === "bar" ? [...new Set(series.filter(s => !s.line).map(slot))] : []
  const span = Math.max(288, categories.length * (bars.length * 9 + 12))
  const step = span / categories.length
  const x = (i: number) => 60 + (i + 0.5) * step
  const plotWidth = span + (other ? 120 : 72)
  const plot = svg("svg", { viewBox: "0 0 " + plotWidth + " 198", "aria-hidden": "true" })
  plot.style.minWidth = plotWidth * 0.84 + "px"
  axis.forEach((mark, i) => {
    plot.append(
      plotText(53, y(mark) + 4, shortNumber(mark), "end"),
      svg("line", {
        x1: 60,
        x2: 60 + span,
        y1: y(mark),
        y2: y(mark),
        stroke: mark === 0 ? "var(--muted)" : "var(--line)",
      }),
    )
    if (other) plot.append(plotText(67 + span, y(mark) + 4, shortNumber(other[i]), "start"))
  })
  const stride = Math.ceil(58 / step)
  categories.forEach((name, i) => {
    if (i % stride === 0) plot.append(plotText(x(i), 185, clipped(name, 4)))
  })
  if (type === "area") areaBands(plot, series, x, y, y2, !!stack)
  if (bars.length) {
    const width = (step * 0.75) / bars.length
    series.forEach((row, j) => {
      if (row.line) return
      const vertical = row.right ? y2 : y
      const size = stack ? Math.min(width - 2, 28) : width - 2
      const offset = (bars.indexOf(slot(row)) - (bars.length - 1) / 2) * width
      row.values.forEach((value, i) => {
        if (value == null) return
        const from = stack?.bases[j][i] ?? 0
        const bottom = vertical(from),
          top = vertical(from + value)
        plot.append(
          svg("rect", {
            "data-row": i,
            x: x(i) + offset - size / 2,
            y: Math.min(top, bottom),
            width: size,
            height: Math.abs(bottom - top),
            rx: stack ? 0 : 2,
            fill: color(j),
          }),
        )
      })
    })
  }
  series.forEach((row, j) => {
    if (type === "bar" && !row.line) return
    let path = ""
    const fill = color(j)
    row.values.forEach((value, i) => {
      if (value == null) return
      const px = x(i)
      const py = (row.right ? y2 : y)(value + (stack?.bases[j][i] ?? 0))
      if (!stack || !stacks(row)) path += (row.values[i - 1] == null ? "M" : "L") + px + " " + py
      plot.append(svg("circle", { "data-row": i, cx: px, cy: py, r: 3, fill }))
    })
    if (path) plot.append(svg("path", { d: path, fill: "none", stroke: fill, "stroke-width": 2 }))
  })
  scroll.append(plot)
  return [scroll, keys]
}
