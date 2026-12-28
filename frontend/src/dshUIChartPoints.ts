// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Point forms and scales follow dsh_ui_chart_model.dart. See THIRD_PARTY_NOTICES.md.
import { tr } from "./i18n"
import { seriesGrid } from "./dshUICsv"
import { el } from "./ui"
import { invalid, items, object, text, type Data } from "./dshUIFields"
import {
  chartFigure,
  chartTable,
  clamp,
  color,
  legend,
  number,
  plotFrame,
  plotText,
  readSeries,
  shortNumber,
  svg,
  ticks,
} from "./dshUIChartCore"

function readPoint(item: unknown) {
  const p: Data = Array.isArray(item)
    ? { x: item[0], y: item[1], size: item[2], label: item[3] }
    : object(item)
  const size = number(p.size ?? p.r ?? p.z ?? 0)
  return {
    x: number(p.x),
    y: number(p.y),
    size: size > 0 ? size : null,
    label: text(p.label ?? p.name ?? "", 40),
  }
}

function objects(raw: Data) {
  let series = raw.series ?? [raw.points]
  if (!Array.isArray(series)) series = [series]
  else if (
    series.every(p =>
      Array.isArray(p)
        ? p.length >= 2 && p.length <= 4 && typeof p[0] !== "object"
        : p && typeof p === "object" && "x" in p && "y" in p,
    )
  )
    series = [series]
  let remaining = 300
  return items(series, 6).map((item, i) => {
    const info: Data = Array.isArray(item) ? { points: item } : object(item)
    const points = items(info.points ?? info.data ?? info.values, remaining).map(readPoint)
    remaining -= points.length
    return { name: text(info.name ?? "", 40).trim() || tr("第 {0} 组", i + 1), points }
  })
}

// Fit in chart coordinates so large offsets in either axis cannot overflow the sums.
function trend(data: { x: number; y: number }[], stroke: string) {
  const x = data.reduce((s, p) => s + p.x, 0) / data.length
  const y = data.reduce((s, p) => s + p.y, 0) / data.length
  const xx = data.reduce((s, p) => s + (p.x - x) ** 2, 0)
  if (xx === 0) return
  const slope = data.reduce((s, p) => s + (p.x - x) * (p.y - y), 0) / xx
  let x1 = Math.min(...data.map(p => p.x)),
    x2 = Math.max(...data.map(p => p.x))
  if (slope !== 0) {
    const atTop = x + (25 - y) / slope,
      atBottom = x + (211 - y) / slope
    x1 = Math.max(x1, Math.min(atTop, atBottom))
    x2 = Math.min(x2, Math.max(atTop, atBottom))
  }
  if (!(x2 > x1)) return
  return svg("line", {
    x1,
    y1: y + slope * (x1 - x),
    x2,
    y2: y + slope * (x2 - x),
    stroke,
    "stroke-width": 1.7,
    "stroke-dasharray": "5 4",
  })
}

export function scatter(raw: Data) {
  const series = objects(raw)
  const points = series.flatMap(s => s.points)
  const max = Math.max(...points.map(p => p.size ?? 0))
  const xMarks = ticks(
    points.map(p => p.x),
    false,
  )
  const yMarks = ticks(
    points.map(p => p.y),
    false,
  )
  const x = (n: number) => 64 + 316 * clamp((n - xMarks[0]) / (xMarks.at(-1)! - xMarks[0]))
  const y = (n: number) => 211 - 186 * clamp((n - yMarks[0]) / (yMarks.at(-1)! - yMarks[0]))
  const xlabel = [text(raw.xLabel ?? "X", 40), text(raw.xUnit ?? "", 12)].filter(Boolean).join(" · ")
  const ylabel = [text(raw.yLabel ?? "Y", 40), text(raw.unit ?? "", 12)].filter(Boolean).join(" · ")
  const title = [max ? tr("气泡图") : tr("散点图"), xlabel, ylabel].join(" · ")
  const { scroll, plot } = plotFrame(418, 245)
  for (const n of xMarks) {
    plot.append(
      svg("line", { x1: x(n), y1: 25, x2: x(n), y2: 211, stroke: n === 0 ? "var(--muted)" : "var(--line)" }),
      plotText(x(n), 235, shortNumber(n)),
    )
  }
  for (const n of yMarks) {
    plot.append(
      svg("line", { x1: 64, y1: y(n), x2: 380, y2: y(n), stroke: n === 0 ? "var(--muted)" : "var(--line)" }),
      plotText(55, y(n) + 4, shortNumber(n), "end"),
    )
  }
  const keys = el("div", "dsh-ui-legend")
  series.forEach((s, i) => {
    keys.append(legend(s.name, i))
    if (raw.trend === true || raw.trend === "true") {
      const fit = trend(
        s.points.map(p => ({ x: x(p.x), y: y(p.y) })),
        color(i),
      )
      if (fit) plot.append(fit)
    }
    for (const p of s.points) {
      const r = p.size ? Math.max(3, 13 * Math.sqrt(p.size / max)) : 4
      const mark = svg("circle", {
        cx: x(p.x),
        cy: y(p.y),
        r,
        fill: color(i),
        "fill-opacity": 0.64,
        stroke: color(i),
      })
      const tag = svg("title", {})
      tag.textContent = [
        s.name,
        p.label,
        xlabel + " " + p.x,
        ylabel + " " + p.y,
        p.size && tr("点大小") + " " + p.size,
      ]
        .filter(Boolean)
        .join(" · ")
      mark.append(tag)
      plot.append(mark)
    }
  })
  return chartFigure(raw, "scatter", title, [scroll, keys], () =>
    chartTable(
      title,
      [tr("系列"), tr("点标签"), xlabel, ylabel, ...(max ? [tr("点大小")] : [])],
      series.flatMap(s => s.points.map(p => [s.name, p.label, p.x, p.y, ...(max ? [p.size] : [])])),
    ),
  )
}

export function radar(raw: Data) {
  const categories = items(raw.categories, 12).map(v => text(v, 40))
  const count = categories.length
  if (count < 3) throw invalid
  const series = readSeries(raw, count, "radar")
  const values = series.flatMap(s => s.values).filter(n => n != null)
  if (!values.length || series.length > 4) throw invalid
  let min = number(raw.min ?? Math.min(0, ...values)),
    max = number(raw.max ?? Math.max(...values))
  if (raw.max == null && max <= min) max = min + Math.max(1, Math.abs(min))
  if (raw.min == null && raw.max == null) {
    const bounds = ticks([min, max], true)
    min = bounds[0]
    max = bounds.at(-1)!
  }
  if (!(max > min) || !Number.isFinite(max - min)) throw invalid
  const title = [tr("雷达图"), shortNumber(min) + " – " + shortNumber(max), text(raw.unit ?? "", 12)]
    .filter(Boolean)
    .join(" · ")
  const { scroll, plot } = plotFrame(356, 264)
  const angle = (i: number) => (2 * Math.PI * i) / count
  const pos = (i: number, r: number) => [178 + r * Math.sin(angle(i)), 132 - r * Math.cos(angle(i))]
  for (const r of [25, 50, 75, 100])
    plot.append(
      svg("polygon", {
        points: categories.map((_, i) => pos(i, r).join(",")).join(" "),
        fill: "none",
        stroke: "var(--line)",
      }),
    )
  categories.forEach((name, i) => {
    const [x2, y2] = pos(i, 100)
    const [x, y] = pos(i, 118)
    const chars = [...name]
    const label = chars.length <= 5 ? name : chars.slice(0, 4).join("") + "…"
    plot.append(svg("line", { x1: 178, y1: 132, x2, y2, stroke: "var(--line)" }), plotText(x, y + 4, label))
  })
  const keys = el("div", "dsh-ui-legend")
  series.forEach((s, j) => {
    keys.append(legend(s.name, j))
    const points = s.values.map((n, i) => (n == null ? null : pos(i, 100 * clamp((n - min) / (max - min)))))
    if (!points.includes(null))
      plot.append(
        svg("polygon", {
          points: points.map(p => p!.join(",")).join(" "),
          stroke: color(j),
          "stroke-width": 2,
          fill: color(j),
          "fill-opacity": 0.12,
        }),
      )
    points.forEach((p, i) => {
      if (!p) return
      const [cx, cy] = p
      const next = points[(i + 1) % count]
      if (points.includes(null) && next)
        plot.append(
          svg("line", { x1: cx, y1: cy, x2: next[0], y2: next[1], stroke: color(j), "stroke-width": 2 }),
        )
      const mark = svg("circle", { cx, cy, r: 3, fill: color(j) })
      const tag = svg("title", {})
      tag.textContent = [s.name, categories[i], s.values[i]].join(" · ")
      mark.append(tag)
      plot.append(mark)
    })
  })
  return chartFigure(
    raw,
    "radar",
    title,
    [scroll, keys],
    () =>
      chartTable(
        title,
        [tr("分类"), ...series.map(s => s.name)],
        categories.map((cat, i) => [cat, ...series.map(s => s.values[i])]),
      ),
    () => seriesGrid(categories, series),
  )
}
