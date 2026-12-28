import { text, type Data } from "./dshUIFields"
import { calendarSpan, dateLabel, digits, timerSpec } from "./dshUITimerData"
import { timerHost } from "./dshUITimerHost"
import { locale, tr } from "./i18n"
import { button, el } from "./ui"
import "./dshUITimer.css"

export type ClockState = { elapsed: number; startedAt?: number }

function show(node: HTMLElement, value: string) {
  if (node.textContent !== value) node.textContent = value
}

function countdown(until: number, label: string) {
  const view = timerHost()
  view.className = "dsh-ui-countdown"
  const head = el("div")
  const direction = el("strong")
  const when = el("small")
  head.append(direction, when)
  const time = el("div")
  time.setAttribute("role", "timer")
  const days = el("strong")
  const clock = el("span", "dsh-ui-clock")
  time.append(days, clock)
  view.append(head, time)
  const format = new Intl.NumberFormat(locale(), {
    style: "unit",
    unit: "day",
    unitDisplay: "long",
    useGrouping: false,
  })
  view.draw = now => {
    const left = until - now
    const span = left < 0 ? calendarSpan(until, now) : calendarSpan(now, until)
    const title = left < 0 ? tr("已经过去") : tr("倒计时")
    show(direction, label ? label + " · " + title : title)
    show(when, dateLabel(until))
    show(days, format.format(span.days))
    show(clock, digits(span.seconds))
    return left >= 0 ? (left % 1000) + 1 : 1000 - (-left % 1000)
  }
  view.draw(Date.now())
  return { view }
}

export function timer(raw: Data, prior?: ClockState) {
  const spec = timerSpec(raw)
  const name = raw.label ?? raw.title
  const value = name == null ? "" : text(name, 16384)
  const label = value.length <= 200 ? value : value.slice(0, 200) + "…"
  if (spec.until != null) return countdown(spec.until, label)
  const duration = spec.duration
  const state: ClockState = { elapsed: 0, ...prior }
  const view = timerHost()
  view.className = "dsh-ui-timer"
  const dial = el("div", "dsh-ui-dial")
  const clock = el("strong", "dsh-ui-clock")
  clock.setAttribute("role", "timer")
  const status = el("small", "dsh-ui-timer-status")
  status.setAttribute("role", "status")
  dial.append(clock, status)
  const controls = el("div", "dsh-ui-timer-actions")
  const reset = button(tr("重来"), undefined, "dsh-ui-timer-reset")
  const toggle = button("", undefined, "primary dsh-ui-timer-toggle")
  controls.append(reset, toggle)
  if (label) view.append(el("strong", "", label))
  view.append(dial, controls)
  if (duration) view.append(el("small", "", tr("时间到仅在卡片内提示，不发送系统通知。")))

  const elapsed = (now: number) =>
    state.elapsed + (state.startedAt == null ? 0 : Math.max(0, now - state.startedAt))
  function stop(ms: number) {
    state.elapsed = ms
    state.startedAt = undefined
  }
  view.draw = now => {
    const ms = elapsed(now)
    const done = duration > 0 && ms >= duration
    if (done) stop(duration)
    const running = state.startedAt != null
    const paused = !running && !done && ms > 0
    const reading = duration
      ? digits(Math.ceil(Math.max(0, duration - ms) / 1000))
      : digits(Math.floor(ms / 1000)) + "." + Math.floor((ms % 1000) / 100)
    const sweep = duration ? Math.min(1, ms / duration) : (ms % 60000) / 60000
    show(clock, reading)
    show(status, done ? tr("时间到") : paused ? tr("已暂停") : "")
    show(toggle, running ? tr("暂停") : paused ? tr("继续") : tr("开始"))
    reset.disabled = !running && !ms
    dial.classList.toggle("done", done)
    dial.style.setProperty("--sweep", sweep * 100 + "%")
    if (!running) return 0
    // The ring only needs a repaint after about half a pixel of movement.
    return duration ? Math.min(1000 - (ms % 1000), Math.max(50, Math.round(duration / 880))) : 100 - (ms % 100)
  }
  toggle.onclick = () => {
    const now = Date.now()
    if (state.startedAt != null) stop(elapsed(now))
    else {
      if (duration && state.elapsed >= duration) state.elapsed = 0
      state.startedAt = now
    }
    view.refresh()
  }
  reset.onclick = () => {
    stop(0)
    view.refresh()
  }
  view.draw(Date.now())
  return { view, state }
}
