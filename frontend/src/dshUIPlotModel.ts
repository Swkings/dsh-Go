// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_plot_model.dart. See THIRD_PARTY_NOTICES.md.
import { invalid, text, type Data } from "./dshUIFields"
import { compileFormula } from "./dshUIFormula"

export type Range = [number, number]
export type Viewport = { x: Range; y: Range }
type Point = { x: number; y: number; label?: string }
type Curve = { name: string; value: (x: number) => number | null }
export type Plot = ReturnType<typeof plotModel>
export const span = ([a, b]: Range) => b - a
// Adding a rounded span to the origin can overshoot the endpoint, even to infinity.
export const at = (r: Range, fraction: number) => (fraction === 1 ? r[1] : r[0] + span(r) * fraction)
export const within = (n: number, [a, b]: Range) => a <= n && n <= b

export function range(value: unknown): Range | null {
  if (!Array.isArray(value) || value.length !== 2 || !value.every(Number.isFinite)) return null
  const [a, b] = value
  return a < b && Number.isFinite(b - a) ? [a, b] : null
}

function fit(values: number[]): Range {
  if (!values.length) return [-1, 1]
  values.sort((a, b) => a - b)
  let lo = values[0],
    hi = values.at(-1)!
  // A pole should not flatten the rest of the curve. Trim only for the fit.
  if (values.length >= 40) {
    const cut = Math.ceil(values.length * 0.01)
    const a = values[cut],
      b = values.at(-cut - 1)!
    if (b > a && hi - lo > 4 * (b - a)) [lo, hi] = [a, b]
  }
  const flat = hi - lo <= Math.max(Math.abs(lo), Math.abs(hi)) * 1e-9
  const room = flat ? Math.max(Math.abs(lo) * 0.1, 1) : hi * 0.08 - lo * 0.08
  const result =
    range([lo - room, hi + room]) ?? range([lo - room, hi]) ?? range([lo, hi + room]) ?? range([lo, hi])
  if (!result) throw invalid
  return result
}

function list(raw: unknown, max: number): unknown[] {
  if (raw == null) return []
  if (!Array.isArray(raw) || raw.length > max) throw invalid
  return raw
}

function record(raw: unknown): raw is Data {
  return raw !== null && typeof raw === "object" && !Array.isArray(raw)
}

function points(raw: unknown[], marks = false) {
  const result: Point[] = []
  for (const item of raw) {
    const point = !marks && Array.isArray(item) && item.length === 2 ? { x: item[0], y: item[1] } : item
    if (!record(point)) continue
    const { x, y, label } = point
    if (typeof x === "number" && typeof y === "number" && Number.isFinite(x) && Number.isFinite(y))
      result.push({ x, y, label: marks && label != null ? text(label, 24) : undefined })
  }
  return result
}

export function sample(curves: Curve[], domain: Range, count: number) {
  return Array.from({ length: count }, (_, i) => {
    const x = at(domain, i / (count - 1))
    return { x, ys: curves.map(curve => curve.value(x)) }
  })
}

export function plotModel(raw: Data, data: unknown) {
  const domain = range(raw.x) ?? range(raw.domain)
  const x: Range = domain ?? [-10, 10]
  const fn = raw.fn ?? raw.fns ?? raw.functions ?? (typeof raw.y === "string" ? raw.y : null)
  const sources = fn == null || Array.isArray(fn) ? list(fn, 4) : [fn]
  const curves: Curve[] = []
  for (const item of sources) {
    const info: Data = record(item) ? item : { fn: item }
    const source = info.fn ?? info.y ?? info.expr
    if (typeof source !== "string") continue
    const evaluate = compileFormula(source, data, "x")
    if (!evaluate) continue
    const own = range(info.x ?? info.domain)
    curves.push({
      name: text(info.name ?? "", 40).trim() || text(source, 256),
      value: n => (own && !within(n, own) ? null : evaluate(n)),
    })
  }
  const pointList = list(raw.points, 200),
    markList = list(raw.marks, 8)
  const scatter = points(pointList),
    marks = points(markList, true)
  if (!curves.length && !scatter.length && !marks.length) throw invalid
  const initial = sample(curves, x, 161)
  const y =
    range(raw.yRange) ??
    range(raw.y) ??
    fit([...initial.flatMap(s => s.ys.filter(n => n !== null)), ...scatter.map(p => p.y), ...marks.map(p => p.y)])
  return {
    home: { x, y },
    curves,
    scatter,
    marks,
    initial,
    xLabel: text(raw.xLabel ?? "x", 12),
    yLabel: text(raw.yLabel ?? "y", 12),
    skipped:
      (raw.x != null && !domain) ||
      sources.length !== curves.length ||
      pointList.length !== scatter.length ||
      markList.length !== marks.length,
  }
}
