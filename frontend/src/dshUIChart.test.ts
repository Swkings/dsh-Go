// @vitest-environment jsdom
import { afterEach, expect, it } from "vitest"
import { assistantMarkdown } from "./dshUI"
import { applyLanguage } from "./i18n"

const categories = ["A", "B", "C"]
function draw(data: object) {
  return assistantMarkdown("~~~dsh-ui\n" + JSON.stringify({ type: "chart", categories, ...data }) + "\n~~~")
}
const values = (root: Element, selector: string) =>
  [...root.querySelectorAll(selector)].map(item => item.textContent)
afterEach(async () => {
  await applyLanguage("zh")
})

it("renders signed grouped bars and exposes the complete, labelled table", () => {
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
  const toggle = view.querySelector("details.dsh-ui-chart-data")!
  toggle.querySelector("summary")!.click()
  expect(toggle.hasAttribute("open")).toBe(true)
  expect(view.querySelector("table")?.getAttribute("aria-label")).toBe("柱状图 · 元")
  expect(values(view, 'th[scope="col"]')).toEqual(["分类", "收入", "支出"])
  expect(values(view, 'th[scope="row"]')).toEqual(categories)
  expect(values(view, "tbody td")).toEqual(["3800", "-340", "4100", "0", "-10", "—"])
  expect(view.querySelector(".dsh-ui-source[open]")).toBeNull()
})

it("accepts array shorthands and skips missing line segments without drawing a false zero", () => {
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
  kind => {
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
  { values: [1, 2, 3], stacked: true },
  { categories: Array(61).fill("x"), values: [0] },
  { series: Array(7).fill([1]) },
  { series: [{ "=": "data.n" }] },
  { series: [1e308, -1e308] },
])("retains the original code for unsupported or invalid charts (%#)", data => {
  const view = draw(data)
  expect(view.querySelector(".dsh-ui-card")).toBeNull()
  expect(view.querySelector("pre > code.language-dsh-ui")).not.toBeNull()
})
