// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_chart_model.dart and dsh_ui_chart_candle.dart. See THIRD_PARTY_NOTICES.md.
import { invalid, items, object, text, type Data } from "./dshUIFields"
import { chartTime, point } from "./dshUIChartCore"

function name(raw: Data, i: number, label: unknown) {
  const fallback = Array.isArray(raw.categories) ? raw.categories[i] : null
  return text(label ?? fallback ?? String(i + 1), 24).trim()
}

function numeric(value: unknown) {
  return typeof value === "number" || typeof value === "string" ? point(value) : null
}

function distribution(values: number[]) {
  const sorted = [...values].sort((a, b) => a - b)
  const q = (p: number) => {
    const at = (sorted.length - 1) * p
    const i = Math.floor(at),
      f = at - i
    if (!f) return sorted[i]
    const gap = sorted[i + 1] - sorted[i]
    // Opposite finite endpoints can be farther apart than Number.MAX_VALUE.
    return Number.isFinite(gap) ? sorted[i] + f * gap : sorted[i] * (1 - f) + sorted[i + 1] * f
  }
  const q1 = q(0.25),
    q3 = q(0.75)
  const reach = (q3 - q1) * 1.5
  const inside: number[] = [],
    outliers: number[] = []
  for (const x of sorted) (x < q1 - reach || x > q3 + reach ? outliers : inside).push(x)
  const five = [inside[0] ?? sorted[0], q1, q(0.5), q3, inside.at(-1) ?? sorted.at(-1)!]
  return { five, source: five, outliers, values }
}

export function boxes(raw: Data) {
  let rows = raw.boxes ?? raw.series ?? raw.groups ?? raw.data
  if (rows == null && Array.isArray(raw.values)) rows = [raw.values]
  if (!Array.isArray(rows) || rows.every(v => typeof v === "number" || typeof v === "string")) rows = [rows]
  let skipped = false
  const result = items(rows, 20)
    .map((item, i) => {
      if (!item || typeof item !== "object") {
        skipped = true
        return null
      }
      const b: Data = Array.isArray(item) ? { values: item } : object(item)
      const label = name(raw, i, b.label ?? b.name)
      const sample = b.values ?? b.data
      if (Array.isArray(sample)) {
        if (sample.length > 2000) throw invalid
        const values = sample.map(numeric).filter(n => n != null)
        if (sample.length !== values.length || !values.length) skipped = true
        return values.length ? { label, ...distribution(values) } : null
      }
      const source = [
        b.min ?? b.low ?? b.lower ?? b.whiskerLow,
        b.q1 ?? b.p25 ?? b.lowerQuartile,
        b.median ?? b.med ?? b.q2 ?? b.p50,
        b.q3 ?? b.p75 ?? b.upperQuartile,
        b.max ?? b.high ?? b.upper ?? b.whiskerHigh,
      ]
        .map(numeric)
        .filter(n => n != null)
      if (source.length !== 5) {
        skipped = true
        return null
      }
      const given = b.outliers ?? []
      if (!Array.isArray(given) || given.length > 200) throw invalid
      const outliers = given.map(numeric).filter(n => n != null)
      if (outliers.length !== given.length) skipped = true
      return { label, five: [...source].sort((a, b) => a - b), source, outliers, values: null }
    })
    .filter(b => b != null)
  if (!result.length) throw invalid
  return { result, skipped }
}

export function candles(raw: Data) {
  const rows = items(raw.candles ?? raw.data ?? raw.ohlc ?? raw.series ?? raw.values, 250)
  let skipped = false
  const result = rows
    .map((item, i) => {
      if (!item || typeof item !== "object") {
        skipped = true
        return null
      }
      const row: Data = Array.isArray(item)
        ? item.length === 4
          ? { o: item[0], h: item[1], l: item[2], c: item[3] }
          : { t: item[0], o: item[1], h: item[2], l: item[3], c: item[4], v: item[5] }
        : object(item)
      const open = numeric(row.o ?? row.open),
        close = numeric(row.c ?? row.close)
      const h = numeric(row.h ?? row.high),
        l = numeric(row.l ?? row.low)
      if (open == null || close == null || h == null || l == null) {
        skipped = true
        return null
      }
      const label = name(raw, i, row.t ?? row.time ?? row.date ?? row.label ?? row.x)
      const v = row.v ?? row.volume ?? row.vol
      const volume = numeric(v)
      if (v != null && (volume == null || volume < 0)) skipped = true
      return { label, open, close, h, l, volume, high: Math.max(h, open, close), low: Math.min(l, open, close) }
    })
    .filter(c => c != null)
  if (!result.length) throw invalid
  return { result, skipped }
}

function wallClock(label: string) {
  const time = chartTime(label)
  if (!time) return null
  const date = new Date(time.value)
  const iso = date.toISOString()
  return {
    date: iso.slice(0, 10),
    day: date.getUTCMonth() + 1 + "/" + date.getUTCDate(),
    timed: time.timed,
    time: iso.slice(11, 19),
  }
}

export function shortTimes(labels: string[]) {
  const dates = labels.map(wallClock).filter(d => d != null)
  if (dates.length !== labels.length) return labels
  if (!dates.some(d => d.timed)) return dates.map(d => d.day)
  const same = dates.every(d => d.date === dates[0].date)
  const seconds = dates.some(
    (d, i) =>
      i > 0 &&
      dates[i - 1].date === d.date &&
      d.time !== dates[i - 1].time &&
      d.time.slice(0, 5) === dates[i - 1].time.slice(0, 5),
  )
  return dates.map(d => (same ? "" : d.day + " ") + d.time.slice(0, seconds ? 8 : 5))
}
