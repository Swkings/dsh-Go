// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted the sign changes in dsh_ui_chart_xy.dart. See THIRD_PARTY_NOTICES.md.
import { color, svg, type Series } from "./dshUIChartCore"

type Scale = (n: number) => number

// A lower layer crossing zero changes the slope of every layer above it.
// Split all bands at the same cuts, stacking each sign independently.
export function areaBands(
  plot: SVGSVGElement,
  series: Series[],
  x: Scale,
  y: Scale,
  y2: Scale,
  stacked: boolean,
) {
  for (let i = 1; i < series[0].values.length; i++) {
    const cuts = new Set([0, 1])
    if (stacked)
      for (const row of series) {
        if (row.right) continue
        const a = row.values[i - 1] ?? 0,
          b = row.values[i] ?? 0
        if ((a > 0 && b < 0) || (a < 0 && b > 0)) cuts.add(a / (a - b))
      }
    const stops = [...cuts].sort((a, b) => a - b)
    for (let j = 1; j < stops.length; j++) {
      const t0 = stops[j - 1],
        t1 = stops[j]
      const x0 = x(i - 1 + t0),
        x1 = x(i - 1 + t1)
      const down = [0, 0],
        up = [0, 0]
      series.forEach((row, k) => {
        const vertical = row.right ? y2 : y
        const accumulate = stacked && !row.right
        const a = row.values[i - 1],
          b = row.values[i]
        if (!accumulate && (a == null || b == null)) return
        const value = (t: number) => (a ?? 0) * (1 - t) + (b ?? 0) * t
        const v0 = value(t0),
          v1 = value(t1)
        if (v0 === 0 && v1 === 0) return
        const base = accumulate ? (v0 + v1 < 0 ? down : up) : [0, 0]
        const edge = "M" + x0 + " " + vertical(base[0] + v0) + "L" + x1 + " " + vertical(base[1] + v1)
        const d = edge + "L" + x1 + " " + vertical(base[1]) + "L" + x0 + " " + vertical(base[0]) + "Z"
        plot.append(svg("path", { d, fill: color(k), "fill-opacity": accumulate ? 0.47 : 0.18 }))
        if (accumulate)
          plot.append(svg("path", { d: edge, stroke: color(k), "stroke-width": 1.6, fill: "none" }))
        base[0] += v0
        base[1] += v1
      })
    }
  }
}
