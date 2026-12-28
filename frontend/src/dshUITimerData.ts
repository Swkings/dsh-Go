import { invalid, type Data } from "./dshUIFields"

const day = 86400000
const two = (n: number) => String(n).padStart(2, "0")

export function digits(seconds: number) {
  const hours = Math.floor(seconds / 3600)
  return (hours ? hours + ":" : "") + two(Math.floor(seconds / 60) % 60) + ":" + two(seconds % 60)
}

export function dateLabel(at: number) {
  const d = new Date(at)
  return (
    d.getFullYear() +
    "-" +
    two(d.getMonth() + 1) +
    "-" +
    two(d.getDate()) +
    " " +
    two(d.getHours()) +
    ":" +
    two(d.getMinutes())
  )
}

// Date.parse treats date-only strings as UTC and accepts non-ISO input on some WebViews.
// Like Dart, interpret a missing zone (including a bare date) in the local calendar.
const moment =
  /^([+-]?\d{4,6})-?(\d{2})-?(\d{2})(?:[ T](\d\d)(?::?(\d\d)(?::?(\d\d)(?:[.,](\d+))?)?)? ?([zZ]|([+-])(\d\d)(?::?(\d\d))?)?)?$/
function parseTarget(raw: unknown) {
  const match = typeof raw === "string" && moment.exec(raw.trim())
  if (!match) throw invalid
  const [
    ,
    year,
    month,
    date,
    hour = "0",
    minute = "0",
    second = "0",
    fraction = "",
    zone,
    sign,
    offsetH = "0",
    offsetM = "0",
  ] = match
  const millis = Number((fraction + "000").slice(0, 3))
  const target = new Date(0)
  if (zone) {
    const offset = (Number(offsetH) * 60 + Number(offsetM)) * (sign === "-" ? -1 : 1)
    target.setUTCFullYear(+year, +month - 1, +date)
    target.setUTCHours(+hour, +minute - offset, +second, millis)
  } else {
    target.setFullYear(+year, +month - 1, +date)
    target.setHours(+hour, +minute, +second, millis)
  }
  if (!Number.isFinite(target.getTime())) throw invalid
  return target.getTime()
}

export function timerSpec(raw: Data) {
  const until = raw.until ?? raw.to ?? raw.date
  if (raw.type === "countdown" || until != null) return { until: parseTarget(until) }
  const seconds = raw.seconds ?? raw.duration
  const value = seconds ?? raw.minutes
  if (value == null) return { duration: 0 }
  if (typeof value !== "number" || !Number.isFinite(value)) throw invalid
  const scale = seconds == null ? 60 : 1
  const duration = Math.round(Math.min(value, day / 1000 / scale) * scale) * 1000
  if (duration <= 0) throw invalid
  return { duration }
}

// A local noon-to-noon span still counts as one day across a clock change.
export function calendarSpan(
  from: number,
  to: number,
  offset = (at: number) => -new Date(at).getTimezoneOffset() * 60000,
) {
  const start = from + offset(from)
  let days = Math.floor((to + offset(to)) / day) - Math.floor(start / day)
  const after = (n: number) => {
    if (!n) return from
    const wall = start + n * day
    return wall - offset(wall - offset(wall))
  }
  let mark = after(days)
  if (mark > to) mark = after(--days)
  return { days, seconds: Math.floor((to - mark) / 1000) }
}
