// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import { ChatHistory } from "./chatHistory"
import { assistantMarkdown } from "./dshUI"
import { applyLanguage, languages, tr } from "./i18n"
import { mountReplay } from "./tools/replay"

const api = vi.hoisted(() => ({ send: vi.fn(), answer: vi.fn() }))
vi.mock("./api", () => ({ api }))
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: () => false } }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const metric = (value: unknown) => ({ type: "metric", label: "result", value })
const fence = (node: unknown) => "~~~dsh-ui\n" + JSON.stringify(node) + "\n~~~"
const q = <T extends HTMLElement = HTMLButtonElement>(root: Element, selector: string) =>
  root.querySelector<T>(selector)!
const values = (root: Element) => [...root.querySelectorAll(".dsh-ui-metric strong")].map(n => n.textContent)
const step = (root: Element) => q(root, '[data-kind="stepper"] button:last-child')
const input = (node: HTMLInputElement | HTMLTextAreaElement, value: string) => {
  node.value = value
  node.dispatchEvent(new Event("input"))
}

function draw(raw: unknown) {
  const view = assistantMarkdown(fence(raw))
  document.body.append(view)
  return view
}

afterEach(async () => {
  document.body.replaceChildren()
  vi.useRealTimers()
  expect(api.send).not.toHaveBeenCalled()
  expect(api.answer).not.toHaveBeenCalled()
  await applyLanguage("zh")
})

// The original live card budget, with its two derived values in declaration order.
const budget = {
  type: "stack",
  v: 2,
  title: "budget",
  data: { price: 5000, qty: 2 },
  calc: { total: "price*qty", half: "total/2" },
  children: [
    metric({ "=": "total", prefix: "¥", digits: 0 }),
    { type: "stepper", label: "Count", bind: "qty", min: 1, max: 9 },
  ],
}

it("recomputes the Dart budget without changing the source, even with a supplied change action", () => {
  const raw = { ...budget, children: [budget.children[0], { ...budget.children[1], onChange: { id: "send" } }] }
  const view = draw(raw)
  expect(values(view)).toEqual(["¥10,000"])
  const plus = step(view)
  plus.click()
  expect(values(view)).toEqual(["¥15,000"])
  plus.click()
  expect(values(view)).toEqual(["¥20,000"])
  expect(q(view, ".dsh-ui-source code").textContent?.trim()).toBe(JSON.stringify(raw))
})

it("keeps the active slider mounted while redrawing a plot, an open data table and the card title", async () => {
  const view = draw({
    type: "stack",
    title: { "=": "p", prefix: "k=" },
    children: [
      { type: "slider", bind: "p", label: "k", value: 1, min: 0, max: 3, step: 0.25, unit: "kg" },
      { type: "plot", fn: "p*x", x: [0, 1], yRange: [0, 3] },
      { type: "table", columns: ["k"], rows: [[{ $: "data.p" }]] },
    ],
  })
  q<HTMLDetailsElement>(view, ".dsh-ui-chart-data").open = true
  q<HTMLDetailsElement>(view, ".dsh-ui-source").open = true
  const slider = q<HTMLInputElement>(view, "input")
  const curve = () => q(view, "path[stroke]").getAttribute("d")
  const before = curve()
  slider.focus()
  input(slider, "1.25")
  expect(q(view, "output").textContent).toBe("1.25 kg")
  expect(curve()).not.toBe(before)
  input(slider, "3")
  expect(q(view, "input")).toBe(slider)
  expect(document.activeElement).toBe(slider)
  expect(curve()).toMatch(/L380\.00 0\.00$/)
  expect(q(view, ".dsh-ui-title").textContent).toBe("k=3")
  expect(q(view, ".dsh-ui-stack > div > table td").textContent).toBe("3")
  expect(view.querySelectorAll("details[open]")).toHaveLength(2)
  await vi.waitFor(() => expect(q(view, ".dsh-ui-chart-data tr:last-child td:last-child")?.textContent).toBe("3"))
})

it("seeds untouched controls, protects nested explicit bindings and keeps decimal steps", () => {
  const body = draw({
    type: "stack",
    calc: { fee: "if(kids,10,20)" },
    children: [
      { type: "toggle", label: "kids", bind: "kids" },
      { type: "stepper", label: "free", value: { "=": "2+3" }, step: 0.1 },
      { type: "slider", label: "inner", bind: "_input0.amount", min: 4, max: 9 },
      metric({ "=": "fee" }),
      metric({ $: "data._input1" }),
      metric({ $: "data._input0.amount" }),
    ],
  })
  expect(values(body)).toEqual(["20", "5", "4"])
  q(body, "input[role=switch]").click()
  const plus = step(body)
  plus.click()
  plus.click()
  plus.click()
  expect(values(body)).toEqual(["10", "5.3", "4"])
  const tiny = draw({ type: "stepper", label: "Amount", min: 0, max: 1, step: 1.01e-9 })
  step(tiny).click()
  expect(q(tiny, "output").textContent).toBe("0.00000000101")
  const offset = draw({ type: "stepper", label: "Amount", min: 0, max: 18, value: 6, step: 10 })
  step(offset).click()
  expect(q(offset, "output").textContent).toBe("16")
  step(offset).click()
  expect(q(offset, "output").textContent).toBe("18")
  expect(step(offset).disabled).toBe(true)
})

it("respects range ordering and recalculates array-index bindings", () => {
  const body = draw([
    { type: "slider", range: true, label: "Interval", bind: "span", min: 0, max: 10, value: [2, 8] },
    metric({ "=": "data.span[1]-data.span[0]" }),
  ])
  const [lo, hi] = body.querySelectorAll<HTMLInputElement>("input[type=range]")
  input(lo, "9")
  expect(lo.value).toBe("8")
  expect(values(body)).toEqual(["0"])
  input(hi, "10")
  expect(values(body)).toEqual(["2"])
})

it("normalizes numeric options, multiple chips, a drop-down and rating buttons", () => {
  const body = draw({
    type: "stack",
    data: { n: 2 },
    children: [
      { type: "segmented", label: "n", bind: "data.n", options: [1, 2, 3] },
      { type: "chips", label: "a", bind: "a", options: ["A", "B", "C"], multi: true, value: ["A"] },
      {
        type: "select",
        label: "s",
        bind: "s",
        options: [
          { label: "First", value: 5 },
          { label: "Second", value: 6 },
        ],
        value: 5,
      },
      { type: "rating", label: "r", bind: "r", max: 3, value: 1 },
      metric({ "=": "n+s+r" }),
      metric({ $: "data.a[0]" }),
    ],
  })
  expect(values(body)).toEqual(["8", "A"])
  expect(q(body, "[data-kind=segmented] [aria-pressed=true]").textContent).toBe("2")
  const third = q(body, "[data-kind=segmented] button:last-child")
  const firstChip = q(body, "[data-kind=chips] button:first-child")
  third.focus()
  third.click()
  expect(document.activeElement).toBe(third)
  expect(third.getAttribute("aria-pressed")).toBe("true")
  q(body, "[data-kind=chips] button:last-child").click()
  firstChip.click()
  expect(firstChip.getAttribute("aria-pressed")).toBe("false")
  const select = q<HTMLSelectElement>(body, "select")
  select.selectedIndex = 2
  select.dispatchEvent(new Event("change"))
  q(body, "[data-kind=rating] button:last-child").click()
  expect(values(body)).toEqual(["12", "C"])
})

it("binds plain text, date, time and number inputs locally, rolling back a failed redraw", () => {
  const view = draw([
    { type: "textField", label: "Note", bind: "meta.note", value: "007", multiline: true, maxLength: 400 },
    { type: "number", label: "Amount", bind: "meta.n", value: 7 },
    { type: "date", label: "Day", bind: "day", minDate: "2024-02-29" },
    { type: "time", label: "Time", bind: "time" },
    metric({ $: "data.meta.note" }),
    metric({ "=": "data.meta.n*2" }),
    metric({ $: "data.day" }),
    metric({ $: "data.time" }),
  ])
  const box = q<HTMLTextAreaElement>(view, "textarea")
  expect(box.value).toBe("007")
  input(box, "<img src=x>")
  input(box, "a".repeat(201))
  expect(box.value).toBe("<img src=x>")
  expect(q(view, ".dsh-ui-incomplete").textContent).toContain("已保留")
  expect(view.querySelector("img")).toBeNull()
  input(q<HTMLInputElement>(view, "input[type=number]"), "2.5")
  input(q<HTMLInputElement>(view, "input[type=date]"), "2024-03-01")
  input(q<HTMLInputElement>(view, "input[type=time]"), "21:10")
  expect(values(view)).toEqual(["<img src=x>", "5", "2024-03-01", "21:10"])
})

it("retains edits, quiz progress and the running clock only for the same source, scope and message", async () => {
  vi.useFakeTimers()
  const history = new ChatHistory(
    document.createElement("div"),
    document.createElement("button"),
    vi.fn(),
    vi.fn(),
  )
  const root = history.root
  history.clear("a")
  document.body.append(root)
  const raw = {
    ...budget,
    children: [...budget.children, { type: "checklist", items: ["A"] }, { type: "timer", seconds: 90 }],
  }
  const source = fence(raw) + "\n\n" + fence(budget)
  function paint(scope = "one", text = source) {
    history.snapshot({
      type: "snapshot",
      scope,
      sessionId: "a",
      messages: [1, 2].map(seq => ({ text, seq, role: "assistant" })),
    })
  }
  paint()
  q(root, ".dsh-ui-checklist input").click()
  q(root, ".dsh-ui-timer-toggle").click()
  vi.advanceTimersByTime(1000)
  step(root).click()
  vi.advanceTimersByTime(1000)
  paint()
  expect(values(root)).toEqual(["¥15,000", "¥10,000", "¥10,000", "¥10,000"])
  expect(q<HTMLInputElement>(root, ".dsh-ui-checklist input").checked).toBe(true)
  expect(q(root, ".dsh-ui-clock").textContent).toBe("01:28")
  await applyLanguage("en")
  history.relabel()
  expect(step(root).getAttribute("aria-label")).toBe("Increase Count")
  expect(values(root)[0]).toBe("¥15,000")
  paint("two")
  expect(values(root)[0]).toBe("¥10,000")
  step(root).click()
  paint("two", source.replace("budget", "different"))
  expect(values(root)[0]).toBe("¥10,000")
  step(root).click()
  history.suspend()
  expect(q<HTMLFieldSetElement>(root, "fieldset").disabled).toBe(true)
  paint("two", source.replace("budget", "different"))
  expect(values(root)[0]).toBe("¥10,000")
  expect(history.messages[0].text).toContain('"qty":2')
})

it("keeps replay drafts separate, dropping them when seeking and disabling on disposal", () => {
  const live = draw(budget)
  const parent = document.createElement("div")
  document.body.append(parent)
  const text = fence(budget)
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
      { type: "reply", t: 2, text: "end" },
    ],
  }
  const dispose = mountReplay(parent, recording)
  step(parent).click()
  expect(values(parent)).toEqual(["¥15,000"])
  expect(values(live)).toEqual(["¥10,000"])
  const seek = q<HTMLInputElement>(parent, ".replay-controls input[type=range]")
  input(seek, "1")
  input(seek, "3")
  expect(values(parent)).toEqual(["¥10,000"])
  dispose()
  step(parent).click()
  expect(values(parent)).toEqual(["¥10,000"])
  expect(recording.entries[1].text).toBe(text)
})

it("does not turn untrusted bindings into writable properties, passwords, forms or scripts", () => {
  const field = { type: "textField", label: "Field", bind: "x" }
  for (const raw of [
    { ...field, password: true },
    { ...field, inputType: "password" },
    { ...field, obscureText: true },
    { ...field, action: { id: "send" } },
    { ...field, pattern: "(.*)" },
    { type: "form", children: [{ type: "form", children: [field] }] },
    [field, { ...field, bind: "data.x" }],
    [field, { ...field, bind: "x.y" }],
    { ...field, type: "slider", max: 1001 },
    { ...field, type: "slider", step: 0.3 },
    { ...field, type: "stepper", step: 1e-10 },
    { ...field, type: "date", maxDate: "2026-02-29" },
    { ...field, type: "select", options: Array.from({ length: 25 }, (_, i) => i) },
    { ...field, type: "slider", value: [{ toString: null }] },
    Array.from({ length: 3 }, () => ({ type: "row", children: Array(11).fill({ type: "toggle", label: "x" }) })),
  ]) {
    const body = draw(raw)
    expect(body.querySelector(".dsh-ui-card")).toBeNull()
    expect(body.querySelector("pre code")).not.toBeNull()
  }
  const view = draw([{ ...field, bind: "__proto__.modified" }, metric({ $: "data.__proto__.modified" })])
  input(q<HTMLInputElement>(view, "input"), "123")
  expect(values(view)).toEqual(["—"])
  expect(Object.hasOwn(Object.prototype, "modified")).toBe(false)
})

it("keeps the privacy hint, controls and labels local in every language", async () => {
  for (const code of Object.keys(languages) as (keyof typeof languages)[]) {
    await applyLanguage(code)
    const view = draw({
      ...budget,
      children: [
        ...budget.children,
        { type: "textField", label: "<img>", value: "token=example", readOnly: true },
      ],
    })
    expect(q(view, ".dsh-ui-local").textContent).toBe(tr("仅在本机计算。请勿输入密码或密钥。"))
    expect(step(view).getAttribute("aria-label")).toBe(tr("增大{0}", "Count"))
    const box = q<HTMLInputElement>(view, "input")
    expect(box.value).toBe("token=••••••")
    expect(box.matches(":disabled")).toBe(true)
    expect(view.querySelector("img,script,[onclick]")).toBeNull()
  }
})
