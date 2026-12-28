// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import { ChatHistory } from "./chatHistory"
import { assistantMarkdown } from "./dshUI"
import { applyLanguage } from "./i18n"

vi.mock("./api", () => ({ api: {} }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const categories = ["A", "B", "C"]
function draw(data: object) {
  return assistantMarkdown("~~~dsh-ui\n" + JSON.stringify({ type: "chart", categories, ...data }) + "\n~~~")
}
const values = (root: Element, selector: string) =>
  [...root.querySelectorAll(selector)].map(item => item.textContent)
async function toggleData(root: ParentNode) {
  const details = root.querySelector<HTMLDetailsElement>(".dsh-ui-chart-data")!
  const toggled = new Promise(resolve => details.addEventListener("toggle", resolve, { once: true }))
  details.querySelector("summary")!.click()
  await toggled
  return details
}

afterEach(async () => {
  await applyLanguage("zh")
})

it("leaves chart tables unbuilt while folded and reuses rows after the first expansion", async () => {
  const view = draw({ values: [1, 2, 3] })
  expect(view.querySelector("table")).toBeNull()
  await toggleData(view)
  const first = view.querySelector("td")
  expect(first?.textContent).toBe("1")
  await toggleData(view)
  await toggleData(view)
  expect(view.querySelectorAll("table")).toHaveLength(1)
  expect(view.querySelector("td")).toBe(first)
})

it("rebuilds only the expanded chart table on snapshot restore, separately from source disclosure", async () => {
  const history = new ChatHistory(
    document.createElement("div"),
    document.createElement("button"),
    vi.fn(),
    vi.fn(),
  )
  history.clear("session")
  const text = '~~~dsh-ui\n{"type":"chart","categories":["a","b"],"values":[3,4]}\n~~~'
  const messages = [1, 2].map(seq => ({ seq, role: "assistant", text }))
  const restore = () => history.snapshot({ type: "snapshot", sessionId: "session", scope: "host", messages })
  restore()
  await toggleData(history.root)
  history.root.querySelector<HTMLDetailsElement>('[data-seq="2"] .dsh-ui-source')!.open = true
  restore()
  expect(history.root.querySelector('[data-seq="2"] table')).toBeNull()
  expect(history.root.querySelector('[data-seq="2"] .dsh-ui-source[open]')).not.toBeNull()
  await vi.waitFor(() =>
    expect(values(history.root, '[data-seq="1"] .dsh-ui-chart-data[open] td')).toEqual(["3", "4"]),
  )
  expect(history.root.querySelectorAll("table")).toHaveLength(1)
})

it("renders signed grouped bars and exposes the complete, labelled table", async () => {
  const view = draw({
    kind: "bar",
    unit: "元",
    caption: "年度",
    series: [
      { name: "收入", values: ["3,800", "4_100", "-10"] },
      { name: "支出", values: [-340, 0] },
    ],
  })
  expect(view.querySelector("figure")?.dataset.kind).toBe("bar")
  expect(view.querySelector("figcaption")?.textContent).toBe("柱状图 · 元")
  expect(view.querySelector("figure > small")?.textContent).toBe("年度")
  const bars = [...view.querySelectorAll(".dsh-ui-plot rect")]
  expect(bars).toHaveLength(5)
  const baseline = Number(view.querySelector(".dsh-ui-plot line[stroke='var(--muted)']")!.getAttribute("y1"))
  expect(Number(bars[0].getAttribute("y"))).toBeLessThan(baseline)
  expect(Number(bars[2].getAttribute("y"))).toBe(baseline)
  expect(Number(bars[4].getAttribute("height"))).toBe(0)
  const toggle = await toggleData(view)
  expect(toggle.hasAttribute("open")).toBe(true)
  expect(view.querySelector("table")?.getAttribute("aria-label")).toBe("柱状图 · 元")
  expect(values(view, 'th[scope="col"]')).toEqual(["分类", "收入", "支出"])
  expect(values(view, 'th[scope="row"]')).toEqual(categories)
  expect(values(view, "tbody td")).toEqual(["3800", "-340", "4100", "0", "-10", "—"])
  expect(view.querySelector(".dsh-ui-source[open]")).toBeNull()
})

it("stacks gains and losses on separate sides of zero and keeps source values beside their net totals", async () => {
  const view = draw({
    kind: "bar",
    stacked: true,
    unit: "元",
    series: [
      { name: "收入", values: [2, -3] },
      { name: "支出", values: [-2, 4] },
      { name: "调整", values: [5, -3] },
      { name: "税费", values: [-3, 4] },
    ],
  })
  expect(view.querySelector("figcaption")?.textContent).toBe("堆叠柱状图 · 元")
  expect(values(view, "svg text").slice(0, -3)).toEqual(["-10", "-5", "0", "5", "10"])
  const bars = [...view.querySelectorAll(".dsh-ui-plot rect")]
  expect(bars).toHaveLength(8)
  const attr = (index: number, name: string) => Number(bars[index].getAttribute(name))
  const bottom = (index: number) => attr(index, "y") + attr(index, "height")
  const zero = Number(view.querySelector(".dsh-ui-plot line[stroke='var(--muted)']")!.getAttribute("y1"))
  expect(attr(0, "x")).toBe(attr(6, "x"))
  expect(attr(0, "x")).toBeLessThan(attr(1, "x"))
  expect(bottom(0)).toBeCloseTo(zero)
  expect(attr(2, "y")).toBeCloseTo(zero)
  expect(bottom(4)).toBeCloseTo(attr(0, "y"))
  expect(attr(6, "y")).toBeCloseTo(bottom(2))
  expect(bottom(7)).toBeCloseTo(attr(3, "y"))
  expect(attr(5, "y")).toBeCloseTo(bottom(1))
  expect(view.querySelector("table")).toBeNull()
  await toggleData(view)
  expect(values(view, "thead th")).toEqual(["分类", "收入", "支出", "调整", "税费", "合计"])
  expect(values(view, "tbody tr:first-child td")).toEqual(["2", "-2", "5", "-3", "2"])
  expect(values(view, "tbody tr:last-child td")).toEqual(["—", "—", "—", "—", "—"])
  expect(view.querySelector(".dsh-ui-source code")?.textContent).toContain('"stacked":true')
})

it.each([
  { kind: "stacked" },
  { kind: "stackedBar" },
  { kind: "stackedColumn" },
  { kind: "columns", stacked: "true" },
  { stacked: true },
])("recognizes stacked aliases and treats a single series as ordinary bars (%#)", data => {
  const view = draw({ ...data, series: [{ kind: "bar", values: [1, 2, 3] }, [4, 5, 6]] })
  expect(view.querySelector("figcaption")?.textContent).toBe("堆叠柱状图")
  expect(view.querySelectorAll(".dsh-ui-plot rect")).toHaveLength(6)
  expect(draw({ ...data, values: [1, 2, 3] }).querySelector("figcaption")?.textContent).toBe("柱状图")
})

it("uses localized stack totals and keeps untrusted labels inert", async () => {
  await applyLanguage("en")
  const label = "<image href='https://example.invalid/unused'/>"
  const view = draw({
    kind: "stackedBar",
    series: [{ name: "<script>x</script>", values: ["0.1", 2, 1000000000000.25] }, [0.2, -2, 0.5]],
    caption: label,
  })
  expect(view.querySelector("figcaption")?.textContent).toBe("Stacked bar chart")
  await toggleData(view)
  expect(view.querySelector("script, image, img, a, [href], [onclick]")).toBeNull()
  expect(view.querySelector("table")?.getAttribute("aria-label")).toBe("Stacked bar chart")
  expect(values(view, "thead th").slice(1)).toEqual(["<script>x</script>", "Series 2", "Total"])
  expect(values(view, "tbody td:last-child")).toEqual(["0.3", "0", "1000000000000.75"])
})

it("accepts array shorthands and skips missing line segments without drawing a false zero", async () => {
  const view = draw({
    kind: "line",
    categories: ["a", "b", "c", "d"],
    series: [
      ["90%", null, 92, 93],
      [92, "unknown", 94, 97],
    ],
  })
  expect(view.querySelectorAll("circle")).toHaveLength(6)
  expect(values(view, ".dsh-ui-legend span")).toEqual(["第 1 组", "第 2 组"])
  await toggleData(view)
  expect(values(view, "tbody td")).toEqual(["90", "92", "—", "—", "92", "94", "93", "97"])
  for (const path of view.querySelectorAll(".dsh-ui-plot path"))
    expect(path.getAttribute("d")?.replace(/[^ML]/g, "")).toBe("MML")
  expect(view.querySelectorAll(".dsh-ui-plot path")).toHaveLength(2)
  expect(values(view, "svg text")).not.toContain("0")
})

it("matches the original axis ranges, including flat lines and all-zero bars", () => {
  expect(values(draw({ kind: "spline", series: [7, 7, 7] }), "svg text").slice(0, -3)).toEqual([
    "6",
    "6.5",
    "7",
    "7.5",
    "8",
  ])
  expect(values(draw({ values: [0, 0, 0] }), "svg text").slice(0, -3)).toEqual(["0", "0.25", "0.5", "0.75", "1"])
  expect(
    values(draw({ kind: "column", series: { values: [3800, 5920, 5021] } }), "svg text").slice(0, -3),
  ).toEqual(["0", "2000", "4000", "6000"])
})

it.each(["pie", "donut", "doughnut", "ring"])(
  "renders %s as a donut of positive first-series values, keeping all source categories in the table",
  async kind => {
    const view = draw({
      kind,
      categories: ["A", "B", "C", "D", "E", "F", "G", "H"],
      series: [{ name: "数量", values: [1, 2, -4, null, 0, 3, -7, 4] }, [8, 9]],
    })
    expect(view.querySelector('figure[data-kind="donut"]')).not.toBeNull()
    expect(view.querySelector("figcaption")?.textContent).toBe("环形图 · 数量")
    expect(view.querySelector(".dsh-ui-ring strong")?.textContent).toBe("10")
    expect(view.querySelectorAll("circle[stroke-dasharray]")).toHaveLength(3)
    expect(values(view, ".dsh-ui-legend strong")).toEqual(["1", "2", "-4", "—", "0", "7"])
    expect(values(view, ".dsh-ui-legend span").at(-1)).toBe("其他7")
    await toggleData(view)
    expect(view.querySelectorAll("tbody tr")).toHaveLength(8)
    expect(values(view, "tbody tr:first-child td")).toEqual(["1", "8"])
  },
)

it("does not execute labels, action data or untrusted SVG; legends and table match the UI language", async () => {
  await applyLanguage("en")
  const label = "<image href='https://example.invalid/x'/>"
  const view = draw({
    kind: "line",
    categories: ["A", "B", "C"],
    series: [{ name: "<script>x</script>", values: [1, 2, 3] }, { values: [2, 4, 5] }],
    caption: label,
  })
  await toggleData(view)
  expect(view.querySelector("script, image, img, a, [href], [onclick]")).toBeNull()
  expect(values(view, "thead th").slice(1)).toEqual(["<script>x</script>", "Series 2"])
  expect(view.querySelector("figure > small")?.textContent).toBe(label)
  expect(view.querySelector(".dsh-ui-chart-data summary")?.textContent).toBe("View data table")
  expect(view.querySelector('svg[aria-hidden="true"]')).not.toBeNull()
})

it.each([
  { kind: "gauge", values: [1, 2, 3] },
  { series: [null, "Infinity", "bad"] },
  { series: [{ axis: "right", values: [1, 2] }] },
  { kind: "line", values: [1, 2, 3], stacked: true },
  { kind: "stackedBar", series: [[1e308], [1e308]] },
  { kind: "stackedBar", series: [[1], { kind: "line", values: [2] }] },
  { kind: "stackedBar", series: [[1], { axis: "right", values: [2] }] },
  { kind: "stackedBar", series: [[1], [{ "=": "data.n" }]] },
  { categories: Array(61).fill("x"), values: [0] },
  { series: Array(7).fill([1]) },
  { series: [{ "=": "data.n" }] },
  { series: [1e308, -1e308] },
])("retains the original code for unsupported or invalid charts (%#)", data => {
  const view = draw(data)
  expect(view.querySelector(".dsh-ui-card")).toBeNull()
  expect(view.querySelector("pre > code.language-dsh-ui")).not.toBeNull()
})
