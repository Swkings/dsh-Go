// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Date precision and milestones from dsh_ui_chart_model.dart. See THIRD_PARTY_NOTICES.md.
import { tr } from "./i18n"
import { invalid, items, object, text, type Data } from "./dshUIFields"
import { chartFigure, chartTable, clamp, color, plotFrame, plotText, point, svg } from "./dshUIChartCore"
import { truncate } from "./dshUIChartFlow"

const day = 86400000
// The wire format is wall time. Zone suffixes do not shift tasks on the timeline.
const datePattern =
  /^\s*(\d{4})\s*[-/.年]\s*(\d{1,2})\s*[-/.月]\s*(\d{1,2})\s*日?(?:(?:\s+|T)(\d{1,2})[:：](\d{2})(?::(\d{2})(?:\.\d+)?)?)?\s*(?:Z|[+-]\d{2}:?\d{2})?\s*$/
function timestamp(raw: unknown) {
  if (typeof raw !== "string") throw invalid
  const m = datePattern.exec(raw)
  if (!m) throw invalid
  const [year, month, date, hour, minute, second] = m.slice(1).map(v => Number(v || 0))
  const d = new Date(0)
  d.setUTCFullYear(year, month - 1, date)
  if (
    month < 1 ||
    month > 12 ||
    date < 1 ||
    d.getUTCDate() !== date ||
    hour > 24 ||
    minute > 59 ||
    second > 59 ||
    (hour === 24 && (minute || second))
  )
    throw invalid
  const value = d.setUTCHours(hour, minute, second)
  return { value, timed: m[4] !== undefined }
}
function task(value: unknown) {
  const row = object(value)
  const start = timestamp(row.start ?? row.from ?? row.begin ?? row.date)
  let from = start.value
  const rawEnd = row.end ?? row.to ?? row.finish ?? row.due
  const days = point(row.days ?? row.duration)
  let to: number | undefined
  let timed = start.timed
  if (rawEnd != null) {
    const end = timestamp(rawEnd)
    timed ||= end.timed
    // A date-only end includes the entire day, even if it is the start day.
    if (end.value < (end.timed ? from : Math.floor(from / day) * day)) {
      to = from + (start.timed ? 0 : day)
      from = end.value
    } else to = end.value + (end.timed ? 0 : day)
  } else if (days != null && days > 0) {
    if (days > 36500) throw invalid
    const minutes = Math.max(1, Math.round(days * 1440))
    to = from + minutes * 60000
    timed ||= minutes % 1440 !== 0
  }
  const milestone = to == null || row.milestone === true || row.milestone === "true"
  const completion = row.progress ?? row.done ?? row.percent
  let progress = milestone ? null : point(completion)
  if (progress != null)
    progress = clamp(progress > 1 || String(completion).trim().endsWith("%") ? progress / 100 : progress)
  const group = text(row.group ?? row.phase ?? row.stage ?? row.category ?? "", 24)
  const name = text(row.name ?? row.label ?? row.title ?? row.task ?? "", 40)
  return { name, group, from, to: milestone ? from : to!, progress, milestone, timed }
}

export function gantt(raw: Data) {
  const source = raw.tasks ?? raw.items ?? raw.data ?? raw.series
  const tasks = items(Array.isArray(source) ? source : [source], 40).map(task)
  const timed = tasks.some(t => t.timed)
  const min = Math.min(...tasks.map(t => t.from))
  const max = Math.max(...tasks.map(t => t.to))
  const x = (value: number) => 124 + (304 * (value - min)) / Math.max(1, max - min)
  const format = (n: number) =>
    new Date(n)
      .toISOString()
      .slice(0, timed ? 19 : 10)
      .replace("T", " ")
  const { plot, scroll } = plotFrame(444, 34 * tasks.length + 36)
  const title = tr("甘特图")
  plot.append(plotText(124, 15, format(min), "start"))
  const last = timed || tasks.some(t => t.milestone && t.from === max) ? max : max - day
  if (last > min) plot.append(plotText(428, 15, format(last), "end"))
  const colors = new Map<string, string>()
  const rows = tasks.map((t, i) => {
    const y = 40 + i * 34
    const start = x(t.from)
    const size = Math.max(1, x(t.to) - start)
    if (!colors.has(t.group)) colors.set(t.group, color(colors.size % 6))
    const fill = colors.get(t.group)!
    plot.append(
      plotText(110, y + 4, truncate(t.name, 8), "end"),
      svg("line", { x1: 124, x2: 428, y1: y, y2: y, stroke: "var(--line)" }),
    )
    if (t.milestone)
      plot.append(
        svg("rect", {
          x: start - 6,
          y: y - 6,
          width: 12,
          height: 12,
          fill,
          transform: "rotate(45 " + start + " " + y + ")",
        }),
      )
    else {
      plot.append(
        svg("rect", {
          x: start,
          y: y - 8,
          width: size,
          height: 16,
          rx: 4,
          fill,
          "fill-opacity": t.progress == null ? 0.85 : 0.22,
        }),
      )
      if (t.progress != null)
        plot.append(svg("rect", { x: start, y: y - 8, width: size * t.progress, height: 16, rx: 4, fill }))
    }
    const label = t.progress == null ? null : Number((t.progress * 100).toFixed(2)) + "%"
    return [
      t.name,
      t.group,
      format(t.from),
      t.milestone ? tr("里程碑") : format(timed ? t.to : t.to - day),
      label,
    ]
  })
  return chartFigure(raw, "gantt", title, [scroll], () =>
    chartTable(title, [tr("任务"), tr("分组"), tr("开始时间"), tr("结束时间"), tr("进度")], rows),
  )
}
