// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import { ChatActivity } from "./chatActivity"
import { OutputRate } from "./runPulse"
import { applyLanguage, languages } from "./i18n"

afterEach(async () => {
  document.body.replaceChildren()
  vi.useRealTimers()
  await applyLanguage("zh")
})

it("uses a 500 ms minimum span, a 2.5 s window and a 1.2 s stall interval", () => {
  const rate = new OutputRate()
  rate.add({ kind: "writing", units: 150 }, 0)
  expect(rate.rate).toBe(30)
  expect(rate.level).toBe(3)
  rate.tick(800)
  expect(rate.level).toBe(3)
  rate.tick(901)
  expect(rate.level).toBe(2)
  rate.add({ kind: "thinking", units: 100 }, 1000)
  rate.add({ kind: "tool", units: 100 }, 2000)
  rate.tick(2600)
  expect(rate.rate).toBe(8)
  rate.tick(3200)
  expect(rate.rate).toBe(8)
  rate.tick(3201)
  expect(rate.rate).toBe(0)
  expect(rate.level).toBe(1)
})

it("holds the fast band down to 60 and applies half of measured correction", () => {
  const rate = new OutputRate()
  rate.add({ kind: "writing", units: 600 }, 0)
  expect(rate.level).toBe(4)
  rate.tick(1000)
  expect(rate.level).toBe(4)
  rate.tick(1100)
  expect(rate.level).toBe(3)
  rate.add({ kind: "usage", scale: 2 }, 1100)
  rate.tick(1200)
  expect(rate.rate).toBe(75)
  expect(rate.level).toBe(3)
})

it("shows approval and compaction ahead of live output and drops the timer in the background", () => {
  vi.useFakeTimers()
  const status = document.createElement("div")
  document.body.append(status)
  const live = new ChatActivity(status)
  live.setRunning(true)
  live.observe({ kind: "thinking", units: 500 })
  const tail = status.querySelector<HTMLElement>(".run-tail")!
  expect(tail.dataset.level).toBe("4")
  expect(status.textContent).toContain("≈100 tokens/秒")
  live.pending("approval")
  expect(status.textContent).toBe("等待确认")
  expect(tail.dataset.level).toBe("0")
  live.compact(true)
  expect(status.textContent).toBe("正在压缩上下文…")
  live.compact(false)
  live.pending("question")
  expect(status.textContent).toBe("等待回答")
  live.pending()
  live.setHidden(false, true, true)
  expect(tail.hidden).toBe(true)
  expect(status.textContent).not.toContain("tokens")
  live.suspend(true)
  expect(vi.getTimerCount()).toBe(0)
  vi.advanceTimersByTime(63000)
  live.suspend(false)
  live.setHidden(false)
  expect(status.textContent).toBe("正在思考…1:03")
  expect(tail.dataset.level).toBe("1")
  live.setRunning(false)
  expect(status.textContent).toBe("")
  expect(vi.getTimerCount()).toBe(0)
})

it("uses translated status labels and clears the first turn's estimate", async () => {
  const live = new ChatActivity(document.body)
  live.setRunning(true)
  live.observe({ kind: "writing", units: 100 })
  live.setRunning(false)
  live.setRunning(true)
  for (const locale of Object.keys(languages)) {
    await applyLanguage(locale)
    for (const kind of ["retry", "tool", "thinking"] as const) {
      live.observe({ kind })
      expect(document.body.textContent).not.toContain("≈")
      expect(document.body.textContent).not.toBe("")
    }
  }
  live.setRunning(false)
})
