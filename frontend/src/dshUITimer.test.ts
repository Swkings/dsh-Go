// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { ChatHistory } from "./chatHistory"
import { assistantMarkdown } from "./dshUI"
import { calendarSpan, digits, timerSpec } from "./dshUITimerData"
import { applyLanguage, languages, tr } from "./i18n"
import { mountReplay } from "./tools/replay"

const api = vi.hoisted(() => ({ send: vi.fn(), answer: vi.fn() }))
vi.mock("./api", () => ({ api }))
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: () => false } }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const tea = { type: "timer", label: "Tea", seconds: 90 }
const start = Date.UTC(2026, 11, 30, 12)
const target = { type: "countdown", label: "New Year", until: "2027-01-01T08:00:00+08:00" }
const fence = (node: unknown) => "~~~dsh-ui\n" + JSON.stringify(node) + "\n~~~"
const q = <T extends HTMLElement = HTMLButtonElement>(root: Element, selector: string) =>
  root.querySelector<T>(selector)!
const clock = (root: Element) => q(root, ".dsh-ui-clock").textContent
const status = (root: Element) => q(root, ".dsh-ui-timer-status").textContent
const toggle = (root: Element) => q(root, ".dsh-ui-timer-toggle")
const reset = (root: Element) => q(root, ".dsh-ui-timer-reset")
function draw(node: unknown) {
  const view = assistantMarkdown(fence(node))
  document.body.append(view)
  return view
}
function conversation() {
  const history = new ChatHistory(
    document.createElement("div"),
    document.createElement("button"),
    vi.fn(),
    vi.fn(),
  )
  history.clear("a")
  document.body.append(history.root)
  return history
}

beforeEach(() => {
  vi.useFakeTimers()
  vi.setSystemTime(start)
})
afterEach(async () => {
  document.body.replaceChildren()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  expect(vi.getTimerCount()).toBe(0)
  expect(api.send).not.toHaveBeenCalled()
  expect(api.answer).not.toHaveBeenCalled()
  vi.useRealTimers()
  await applyLanguage("zh")
})

it("starts only on request, pauses, resumes, finishes once and can restart or reset", () => {
  const view = draw(tea)
  expect(clock(view)).toBe("01:30")
  expect(reset(view).disabled).toBe(true)
  expect(vi.getTimerCount()).toBe(0)
  toggle(view).click()
  vi.advanceTimersByTime(999)
  expect(clock(view)).toBe("01:30")
  vi.advanceTimersByTime(29001)
  expect(clock(view)).toBe("01:00")
  toggle(view).click()
  expect(status(view)).toBe("已暂停")
  expect(toggle(view).textContent).toBe("继续")
  expect(vi.getTimerCount()).toBe(0)
  vi.advanceTimersByTime(30000)
  expect(clock(view)).toBe("01:00")
  toggle(view).click()
  vi.advanceTimersByTime(61000)
  expect(clock(view)).toBe("00:00")
  expect(status(view)).toBe("时间到")
  expect(toggle(view).textContent).toBe("开始")
  expect(vi.getTimerCount()).toBe(0)
  toggle(view).click()
  expect(clock(view)).toBe("01:30")
  vi.advanceTimersByTime(1500)
  reset(view).click()
  expect(clock(view)).toBe("01:30")
  expect(status(view)).toBe("")
  expect(reset(view).disabled).toBe(true)
  expect(vi.getTimerCount()).toBe(0)
})

it("keeps tenths and the fraction of a second banked through a stopwatch pause", () => {
  const view = draw({ type: "timer" })
  expect(clock(view)).toBe("00:00.0")
  toggle(view).click()
  vi.advanceTimersByTime(1234)
  expect(clock(view)).toBe("00:01.2")
  toggle(view).click()
  vi.advanceTimersByTime(5000)
  toggle(view).click()
  vi.advanceTimersByTime(66)
  expect(clock(view)).toBe("00:01.3")
  vi.setSystemTime(Date.now() + 3600000)
  vi.advanceTimersByTime(100)
  expect(clock(view)).toBe("1:00:01.4")
  reset(view).click()
  expect(clock(view)).toBe("00:00.0")
})

it("follows duration aliases, positive rounding and the one-day cap before converting minutes", () => {
  expect(clock(draw({ type: "timer", minutes: 25 }))).toBe("25:00")
  expect(clock(draw({ type: "timer", duration: 1.5, minutes: 15 }))).toBe("00:02")
  expect(clock(draw({ type: "timer", seconds: 1e308 }))).toBe("24:00:00")
  expect(clock(draw({ type: "timer", minutes: 1e308 }))).toBe("24:00:00")
  expect(digits(3909)).toBe("1:05:09")
})

it("reads ISO local dates and signed offsets without browser-specific parsing", () => {
  expect(timerSpec(target)).toEqual({ until: Date.UTC(2027, 0, 1) })
  expect(timerSpec({ type: "timer", to: "20261231T190000-05" })).toEqual({ until: Date.UTC(2027, 0, 1) })
  expect(timerSpec({ type: "timer", date: "2027-01-01" })).toEqual({ until: new Date(2027, 0, 1).getTime() })
  expect(timerSpec({ type: "countdown", until: "2027-01-01 12:34:56.12345" })).toEqual({
    until: new Date(2027, 0, 1, 12, 34, 56, 123).getTime(),
  })
})

it("shows local calendar days and elapsed time after the target without polling every frame", () => {
  const view = draw(target)
  expect(q(view, ".dsh-ui-countdown").textContent).toContain("New Year")
  expect(q(view, "[role=timer] strong").textContent).toContain("1")
  expect(clock(view)).toBe("12:00:00")
  expect(view.querySelector(".dsh-ui-timer-toggle")).toBeNull()
  expect(vi.getTimerCount()).toBe(1)
  const tick = vi.spyOn(window, "setTimeout")
  vi.advanceTimersByTime(2500)
  expect(clock(view)).toBe("11:59:57")
  expect(tick.mock.calls.length).toBeLessThanOrEqual(3)
  vi.setSystemTime(Date.UTC(2027, 0, 1, 0, 0, 1))
  vi.advanceTimersByTime(1000)
  expect(q(view, ".dsh-ui-countdown").textContent).toContain("已经过去")
  expect(clock(view)).toBe("00:02")
})

it("counts short and long local days and distinguishes both occurrences of a repeated hour", () => {
  const york = (ms: number) =>
    (ms < Date.UTC(2027, 2, 14, 7) || ms >= Date.UTC(2027, 10, 7, 6) ? -5 : -4) * 3600000
  expect(calendarSpan(Date.UTC(2027, 2, 13, 17), Date.UTC(2027, 2, 15, 16), york)).toEqual({ days: 2, seconds: 0 })
  expect(calendarSpan(Date.UTC(2027, 2, 13, 17), Date.UTC(2027, 2, 15, 15), york)).toEqual({
    days: 1,
    seconds: 23 * 3600,
  })
  expect(calendarSpan(Date.UTC(2027, 10, 6, 16), Date.UTC(2027, 10, 8, 17), york)).toEqual({ days: 2, seconds: 0 })
  expect(calendarSpan(Date.UTC(2027, 10, 7, 6, 30), Date.UTC(2027, 10, 7, 6, 45), york)).toEqual({
    days: 0,
    seconds: 900,
  })
  expect(calendarSpan(Date.UTC(2027, 10, 7, 5, 30), Date.UTC(2027, 10, 7, 6, 45), york)).toEqual({
    days: 0,
    seconds: 4500,
  })
})

it.each([
  { type: "timer", seconds: 0.1 },
  { type: "timer", duration: -1 },
  { type: "timer", seconds: "90" },
  { type: "countdown", minutes: 4 },
  { type: "countdown", until: "soon" },
  { type: "timer", date: 12 },
  { ...tea, bind: "run" },
  { ...tea, action: { id: "alarm" } },
  [target, { type: "submit" }],
])("leaves invalid or active cards as inert source without starting clocks (%#)", node => {
  const view = draw(node)
  expect(view.querySelector(".dsh-ui-card")).toBeNull()
  expect(view.querySelector("pre code")?.textContent?.trim()).toBe(JSON.stringify(node))
  expect(vi.getTimerCount()).toBe(0)
})

it("stops work in the background, catches up on foreground and never asks for alarms", () => {
  const permission = vi.fn()
  vi.stubGlobal("Notification", { requestPermission: permission })
  const hidden = vi.spyOn(document, "hidden", "get").mockReturnValue(false)
  const view = draw([tea, target])
  toggle(view).click()
  vi.advanceTimersByTime(1000)
  hidden.mockReturnValue(true)
  document.dispatchEvent(new Event("visibilitychange"))
  expect(vi.getTimerCount()).toBe(0)
  vi.advanceTimersByTime(100000)
  expect(clock(view)).toBe("01:29")
  hidden.mockReturnValue(false)
  document.dispatchEvent(new Event("visibilitychange"))
  expect(clock(view)).toBe("00:00")
  expect(status(view)).toBe("时间到")
  expect(permission).not.toHaveBeenCalled()
  expect(vi.getTimerCount()).toBe(1)
  window.dispatchEvent(new Event("pagehide"))
  expect(vi.getTimerCount()).toBe(0)
  window.dispatchEvent(new Event("pageshow"))
  expect(vi.getTimerCount()).toBe(1)
  view.remove()
  expect(vi.getTimerCount()).toBe(0)
})

it("resumes a still-mounted clock when a hidden or inert ancestor is released", async () => {
  const view = draw(tea)
  toggle(view).click()
  for (const attribute of ["hidden", "inert"]) {
    view.setAttribute(attribute, "")
    vi.advanceTimersByTime(5000)
    expect(vi.getTimerCount()).toBe(0)
    view.removeAttribute(attribute)
    await Promise.resolve()
    expect(vi.getTimerCount()).toBe(1)
  }
  expect(clock(view)).toBe("01:20")
})

it("does not tick before connection, offscreen, or after a queued observation for a removed card", () => {
  let show!: (ratio: number) => void
  const disconnect = vi.fn()
  vi.stubGlobal(
    "IntersectionObserver",
    class {
      constructor(callback: (entries: { intersectionRatio: number }[]) => void) {
        show = ratio => callback([{ intersectionRatio: ratio }])
      }
      observe() {}
      disconnect = disconnect
    },
  )
  const view = assistantMarkdown(fence(tea))
  expect(vi.getTimerCount()).toBe(0)
  document.body.append(view)
  show(1)
  toggle(view).click()
  expect(vi.getTimerCount()).toBe(1)
  show(0.3)
  expect(vi.getTimerCount()).toBe(0)
  vi.advanceTimersByTime(5000)
  show(0.6)
  expect(clock(view)).toBe("01:25")
  view.remove()
  expect(disconnect).toHaveBeenCalled()
  show(1)
  expect(vi.getTimerCount()).toBe(0)
})

it("restores per-node running and paused clocks on the same history repaint but not changed sources, hosts or sessions", async () => {
  const history = conversation()
  const root = history.root
  const text = fence([tea, tea, { type: "checklist", items: ["Cup"] }]) + "\n\n" + fence(tea)
  function show(scope = "here", source = text) {
    history.snapshot({
      type: "snapshot",
      sessionId: "a",
      scope,
      messages: [1, 2].map(seq => ({ role: "assistant", seq, text: source })),
    })
  }
  const timers = () => root.querySelectorAll(".dsh-ui-timer")
  show()
  toggle(timers()[1]).click()
  q<HTMLInputElement>(root, ".dsh-ui-checklist input").click()
  vi.advanceTimersByTime(2000)
  toggle(timers()[2]).click()
  vi.advanceTimersByTime(1000)
  toggle(timers()[2]).click()
  show()
  expect(vi.getTimerCount()).toBe(1)
  expect([...timers()].map(clock)).toEqual(["01:30", "01:27", "01:29", "01:30", "01:30", "01:30"])
  await applyLanguage("en")
  vi.advanceTimersByTime(0) // Flush the language preference storage event.
  history.relabel()
  expect(status(timers()[2])).toBe("Paused")
  expect(q<HTMLInputElement>(root, ".dsh-ui-checklist input").checked).toBe(true)
  expect(history.messages[0].text).toBe(text)
  show("here", text.replace("Tea", "Soup"))
  expect(vi.getTimerCount()).toBe(0)
  expect(clock(timers()[1])).toBe("01:30")
  expect(clock(timers()[2])).toBe("01:29")
  toggle(timers()[1]).click()
  show("other", text.replace("Tea", "Soup"))
  expect(vi.getTimerCount()).toBe(0)
  expect(clock(timers()[2])).toBe("01:30")
  toggle(timers()[2]).click()
  history.suspend()
  expect(vi.getTimerCount()).toBe(0)
  show("other", text.replace("Tea", "Soup"))
  expect(toggle(timers()[2]).textContent).toBe("Start")
  toggle(timers()[0]).click()
  history.clear("b")
  expect(vi.getTimerCount()).toBe(0)
})

it("releases replay clocks on seek and disposal without affecting the active chat", () => {
  const history = conversation()
  const text = fence(tea)
  history.append({ text, seq: 1, role: "assistant" })
  toggle(history.root).click()
  const root = document.createElement("div")
  document.body.append(root)
  const recording = {
    v: 2,
    schema: 1,
    title: "Replay",
    start: "",
    assets: {},
    thinking: false,
    tools: false,
    entries: [
      { type: "user", t: 0, text },
      { type: "reply", t: 1, text },
      { type: "reply", t: 2, text: fence(target) },
    ],
  }
  const dispose = mountReplay(root, recording)
  expect(toggle(root).textContent).toBe("开始")
  toggle(root).click()
  expect(vi.getTimerCount()).toBe(3)
  const seek = q<HTMLInputElement>(root, "input[type=range]")
  seek.value = "1"
  seek.dispatchEvent(new Event("input"))
  expect(vi.getTimerCount()).toBe(1)
  seek.value = "3"
  seek.dispatchEvent(new Event("input"))
  expect(toggle(root).textContent).toBe("开始")
  toggle(root).click()
  dispose()
  expect(vi.getTimerCount()).toBe(1)
  vi.advanceTimersByTime(1000)
  expect(clock(history.root)).toBe("01:29")
  expect(recording.entries[1].text).toBe(text)
})

it("shows masked, noninteractive timer labels and localized controls in all languages", async () => {
  for (const lang of Object.keys(languages)) {
    await applyLanguage(lang)
    const raw = fence([
      { ...tea, label: "token=sample" },
      { ...target, label: "<img src=x>" },
    ]).replace("token=", "token\\u003d")
    const view = assistantMarkdown(raw)
    document.body.append(view)
    expect(q(view, ".dsh-ui-timer").textContent).toContain("token=••••••")
    expect(q(view, ".dsh-ui-countdown").textContent).toContain(tr("倒计时"))
    expect(view.querySelector("img,script,a,iframe")).toBeNull()
    expect(toggle(view).textContent).toBe(tr("开始"))
    expect(reset(view).textContent).toBe(tr("重来"))
    toggle(view).click()
    expect(toggle(view).textContent).toBe(tr("暂停"))
    vi.advanceTimersByTime(100)
    toggle(view).click()
    expect(toggle(view).textContent).toBe(tr("继续"))
    expect(status(view)).toBe(tr("已暂停"))
    view.remove()
  }
})
