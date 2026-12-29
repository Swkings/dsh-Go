// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { ChatHistory } from "./chatHistory"
import { assistantMarkdown } from "./dshUI"
import { applyLanguage, languages, tr } from "./i18n"
import { mountReplay } from "./tools/replay"

vi.mock("./api", () => ({ api: {} }))
vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: () => false } }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const writeText = vi.fn(async (_: string) => {})
const wide = {
  type: "table",
  columns: ["Name", "Change", "Info", "Code"],
  rows: [
    ["A", "-1.4%", "=3+4", "yes"],
    ["Z", "−10%", "@SUM(A1)", "yes"],
    ["C", "1,200", "<b>", "token=demo"],
    ["D", "", "", "yes"],
  ],
}
const chart = {
  type: "chart",
  kind: "stacked",
  categories: ["A", "B"],
  series: [
    { name: "East", values: [3, 1] },
    { name: "West", values: [1, 5] },
  ],
}
const q = <T extends Element = HTMLButtonElement>(root: ParentNode, selector: string) =>
  root.querySelector<T>(selector)!
const fence = (node: object) => "~~~dsh-ui\n" + JSON.stringify(node) + "\n~~~"
function render(node: object) {
  const body = assistantMarkdown(fence(node))
  document.body.append(body)
  return body
}
function expand(body: Element) {
  q(body, ".dsh-ui-expand").click()
  return q<HTMLDialogElement>(body, "dialog.dsh-ui-detail[open]")
}
function search(view: Element, value: string) {
  const input = q<HTMLInputElement>(view, "input[type=search]")
  input.value = value
  input.dispatchEvent(new Event("input"))
}
const first = (view: Element) =>
  [...view.querySelectorAll("tbody tr > :first-child")].map(cell => cell.textContent)
const key = (target: Element, key: string) =>
  target.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }))

beforeEach(() => {
  vi.stubGlobal("navigator", { clipboard: { writeText }, languages: ["zh"] })
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
    q(this, "header button").focus()
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
afterEach(async () => {
  document.body.replaceChildren()
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  await applyLanguage("zh")
})

it("uses the original table threshold and leaves donut aliases, gauges and broken input inline", () => {
  const tall = { type: "table", columns: ["Name", "A", "B"], rows: Array(6).fill(["A"]) }
  for (const data of [
    tall,
    { ...chart, kind: "pie" },
    { type: "chart", kind: "gauge", value: 42 },
    { ...wide, rows: [["overflow", 1, 2, 3, 4]] },
  ]) {
    expect(render(data).querySelector(".dsh-ui-expand")).toBeNull()
  }
  for (const data of [wide, { ...tall, rows: [...tall.rows, ["B"]] }]) {
    expect(render(data).querySelector(".dsh-ui-expand")).not.toBeNull()
  }
})

it("leaves the interactive plot with its own expansion control", () => {
  const body = render({ type: "plot", fn: "x" })
  expect(body.querySelector(".dsh-ui-plot-controls button")).not.toBeNull()
  expect(body.querySelector(".dsh-ui-expand")).toBeNull()
})

it("filters literal masked cells, cycles numeric ordering and copies only visible rows in that order", async () => {
  const body = render(wide)
  const source = q<HTMLTableElement>(body, "table")
  const dialog = expand(body)
  expect(dialog.textContent).not.toContain("demo")
  expect(dialog.querySelector("b")).toBeNull()
  const header = q<HTMLTableCellElement>(dialog, "thead th:nth-child(2)")
  const order = q(header, "button")
  key(q(dialog, "thead button"), "ArrowRight")
  expect(document.activeElement).toBe(order)
  key(order, "End")
  expect(document.activeElement).toBe(q(dialog, "thead th:last-child button"))
  key(order, "Home")
  expect(document.activeElement).toBe(q(dialog, "thead button"))
  order.click()
  expect(first(dialog)).toEqual(["Z", "A", "C", "D"])
  expect(header.getAttribute("aria-sort")).toBe("ascending")
  search(dialog, "YES")
  expect(first(dialog)).toEqual(["Z", "A", "D"])
  expect(writeText).not.toHaveBeenCalled()
  q(dialog, ".dsh-ui-csv button").click()
  expect(writeText).toHaveBeenCalledWith("Name,Change,Info,Code\nZ,−10%,'@SUM(A1),yes\nA,-1.4%,'=3+4,yes\nD,,,yes")
  await vi.waitFor(() => expect(dialog.textContent).toContain("已复制"))
  search(dialog, "demo")
  expect(first(dialog)).toEqual([])
  expect(dialog.querySelector(".dsh-ui-csv")).toBeNull()
  search(dialog, "<B>")
  expect(first(dialog)).toEqual(["C"])
  search(dialog, "")
  order.click()
  expect(first(dialog)).toEqual(["C", "A", "Z", "D"])
  order.click()
  expect(first(dialog)).toEqual(first(source))
  expect(header.getAttribute("aria-sort")).toBe("none")
  order.click()
  expect(first(source)).toEqual(["A", "Z", "C", "D"])
  key(order, "Escape")
  expect(document.querySelector("dialog")).toBeNull()
  expect(document.activeElement).toBe(q(body, ".dsh-ui-expand"))
  expect(first(expand(body))).toEqual(first(source))
})

it("keeps manual CSV fallback inside the dialog and drops it after a filter change", async () => {
  writeText.mockRejectedValueOnce(new Error("denied"))
  const dialog = expand(render(wide))
  q(dialog, ".dsh-ui-csv button").click()
  await vi.waitFor(() => expect(dialog.querySelector("textarea")).not.toBeNull())
  const manual = q<HTMLTextAreaElement>(dialog, "textarea")
  expect(manual.value).toContain("'=3+4")
  expect(manual.value).not.toContain("demo")
  expect(document.activeElement).toBe(manual)
  search(dialog, "D")
  expect(manual.isConnected).toBe(false)
})

it("reads stacked marks by original row even after a table sort and preserves raw series for CSV", () => {
  const body = render(chart)
  const view = expand(body)
  expect(view.querySelector("table")).toBeNull()
  const graph = q(view, ".dsh-ui-detail-graph")
  const read = () => q(view, ".dsh-ui-readout").textContent
  const tap = () => q(graph, 'rect[data-row="0"]').dispatchEvent(new MouseEvent("click", { bubbles: true }))
  tap()
  expect(read()).toBe("A · East 3 · West 1 · 合计 4")
  key(graph, "+")
  expect(q(view, ".dsh-ui-zoom").textContent).toBe("125%")
  key(graph, "0")
  expect(q(view, ".dsh-ui-zoom").textContent).toBe("100%")
  const toggle = q(view, ".dsh-ui-chart-tools > button")
  toggle.click()
  expect(graph.hidden).toBe(true)
  q(view, "thead th:nth-child(2) button").click()
  expect(first(view)).toEqual(["B", "A"])
  q(view, ".dsh-ui-csv button").click()
  expect(writeText).toHaveBeenCalledWith(",East,West\nB,1,5\nA,3,1")
  toggle.click()
  tap()
  expect(read()).toBe("A · East 3 · West 1 · 合计 4")
  expect(body.querySelector(".dsh-ui-chart-data table")).toBeNull()
  q(view, "header button").click()
  expect(document.activeElement).toBe(q(body, ".dsh-ui-expand"))
})

it.each([
  [{ type: "chart", kind: "heatmap", x: ["X"], y: ["Y"], values: [[8]] }, "td", "Y · X · 8", true],
  [{ type: "chart", kind: "funnel", data: [["A", 3]] }, "rect", "A · 3", false],
  [
    { type: "chart", kind: "line", categories: ["B"], series: [{ name: "A", values: [2] }] },
    "circle",
    "B · A 2",
    true,
  ],
  [
    { type: "chart", kind: "gantt", tasks: [{ name: "Task", start: "2026-01-01", end: "2026-01-05" }] },
    "rect",
    "Task · ",
    false,
  ],
] as const)("reads chart values locally and shows CSV only where supported: %o", (node, selector, value, csv) => {
  const view = expand(render(node))
  q(view, ".dsh-ui-detail-graph " + selector).dispatchEvent(new MouseEvent("click", { bubbles: true }))
  expect(q(view, ".dsh-ui-readout").textContent).toContain(value)
  q(view, ".dsh-ui-chart-tools > button").click()
  expect(!!view.querySelector(".dsh-ui-csv")).toBe(csv)
})

it("keeps dialog ownership with the correct replay or chat through seek, suspension and disposal", () => {
  const history = new ChatHistory(
    document.createElement("div"),
    document.createElement("button"),
    vi.fn(),
    vi.fn(),
  )
  history.clear("one")
  const replay = document.createElement("div")
  document.body.append(history.root, replay)
  const text = fence(wide).replace("token=", "tok\\u0065n=")
  history.append({ seq: 1, role: "assistant", text })
  const dispose = mountReplay(replay, {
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
    ],
  })
  const playback = expand(replay)
  history.suspend()
  expect(playback.open).toBe(true)
  const seek = q<HTMLInputElement>(replay, "input[type=range]")
  seek.value = "1"
  seek.dispatchEvent(new Event("input"))
  expect(playback.isConnected).toBe(false)
  expect(replay.querySelector(".dsh-ui-expand")).toBeNull()
  seek.value = "2"
  seek.dispatchEvent(new Event("input"))
  const reopened = expand(replay)
  dispose()
  expect(reopened.open).toBe(false)
  history.clear("two")
  history.append({ seq: 1, role: "assistant", text: fence(chart) })
  const live = expand(history.root)
  history.suspend()
  expect(live.open).toBe(false)
  expect(document.querySelector("dialog[open]")).toBeNull()
})

it("localizes the controls, including the keyboard sorting label, on each opening", async () => {
  for (const lang of Object.keys(languages)) {
    await applyLanguage(lang)
    const body = render(wide)
    expect(q(body, ".dsh-ui-expand").textContent).toBe(tr("全屏查看"))
    const view = expand(body)
    expect(q(view, "thead button").getAttribute("aria-label")).toBe(tr("按 {0} 排序", "Name"))
    expect(q(view, "input").getAttribute("aria-label")).toBe(tr("搜索表格"))
    q(view, "header button").click()
  }
})
