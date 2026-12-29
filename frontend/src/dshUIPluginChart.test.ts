// @vitest-environment jsdom
import { afterEach, expect, it } from "vitest"
import inputs from "../../sdk/plugin-kit/test/parity/inputs.json?raw"
import { applyLanguage, languages, tr } from "./i18n"
import { pluginView } from "./dshUIPlugin"

async function data(view: Element) {
  const detail = view.querySelector<HTMLDetailsElement>(".dsh-ui-chart-data")!
  const toggled = new Promise(resolve => detail.addEventListener("toggle", resolve, { once: true }))
  detail.open = true
  await toggled
  return [...detail.querySelectorAll("tbody tr")].map(row => [...row.children].map(col => col.textContent))
}

const base = { type: "chart", categories: ["A", "B"] }
const stack = (...children: unknown[]) => ({ type: "stack", children })
afterEach(async () => {
  await applyLanguage("zh")
})

it("renders the SDK chart-problems fixture without losing valid siblings or inventing radar support", async () => {
  const source = JSON.parse(inputs).find((value: { name: string }) => value.name === "chart-problems")
  const view = pluginView(source.view, source.budget)!
  expect(view).toBeDefined()
  const figures = [...view.querySelectorAll("figure")]
  expect(figures.map(f => f.dataset.kind)).toEqual(["bar", "donut"])
  expect(await data(figures[0])).toEqual([
    ["a", "1", "1"],
    ["b", "2", "2"],
    ["c", "—", "—"],
  ])
  expect(await data(figures[1])).toEqual([["a", "1"]])
  expect(figures[1].textContent).toContain("只画第一组数据")
  expect(view.querySelector(".dsh-ui-empty")?.textContent).toBe("暂无数据")
  expect(view.textContent).toContain("图表无法显示")
})

it("uses only plugin aliases and axes, keeping categorical numbers, gaps and the first row of a ring", async () => {
  const series = [{ name: "x", values: ["2,075", "3 %", "ignore"], kind: "line", axis: "right" }, ["1_200", null]]
  for (const [kind, aliases] of Object.entries({
    bar: ["column", "columns", "stacked", "combo", "radar", "unknown"],
    hbar: ["barh", "horizontal", "horizontalBar"],
    line: ["spline"],
    area: ["area"],
    donut: ["doughnut", "pie", "ring"],
  })) {
    for (const alias of aliases) {
      const raw = { ...base, v: 2, kind: alias, series, unitRight: "hidden", stacked: true }
      const view = pluginView(raw, "toolCard")!
      expect(view.querySelector("figure")?.dataset.kind).toBe(kind)
      expect(view.textContent).not.toMatch(/堆叠|组合|右轴|hidden/)
      expect(await data(view)).toEqual(
        kind === "donut"
          ? [
              ["A", "2075"],
              ["B", "3"],
            ]
          : [
              ["A", "2075", "1200"],
              ["B", "3", "—"],
            ],
      )
    }
  }
})

it("distinguishes empty bound data from invalid charts and preserves the ordinary result fallback", () => {
  const invalid = { ...base, series: [{ values: "invalid" }] }
  const metric = { type: "metric", label: "This week", value: "17" }
  for (const profile of ["toolCard", "panel"] as const) {
    for (const raw of [
      { categories: [] },
      { series: [], values: [1] },
      { series: { values: [] } },
      { values: [null, "bad"] },
    ]) {
      const view = pluginView(stack(metric, { ...base, ...raw }), profile)!
      expect(view.querySelector(".dsh-ui-empty")).not.toBeNull()
      expect(view.textContent).toContain("This week")
    }
    expect(pluginView(invalid, profile)).toBeUndefined()
    expect(pluginView(stack(invalid, invalid), profile)).toBeUndefined()
    expect(pluginView(stack(metric, invalid), profile)?.textContent).toContain("This week")
    expect(pluginView({ ...base, series: [1, "2"] }, profile)?.querySelector("figure")).toBeTruthy()
    expect(pluginView({ ...base, series: { values: [0] } }, profile)?.querySelector("figure")).toBeTruthy()
    expect(pluginView({ ...base, values: [1, 2] }, profile)?.querySelector("figure")).toBeTruthy()
  }
})

it("marks SDK truncation in all languages and keeps captions literal", async () => {
  const categories = Array.from({ length: 61 }, (_, i) => String(i))
  const series = Array.from({ length: 7 }, () => ({ name: "series name".repeat(6), values: categories }))
  for (const locale of Object.keys(languages)) {
    await applyLanguage(locale)
    const node = { ...base, caption: "<script>label</script>", categories, series }
    const view = pluginView(stack(node, { ...node, kind: "donut" }, base), "panel")!
    expect(view.querySelector("script,a,form,iframe")).toBeNull()
    expect(view.textContent).toContain(node.caption)
    for (const message of [
      tr("只显示前 {0} 个点", 60),
      tr("只显示前 {0} 组数据", 6),
      tr("只画第一组数据"),
      tr("图表无法显示"),
    ])
      expect(view.textContent).toContain(message)
    const rows = await data(view)
    expect(rows.length).toBe(60)
    expect(rows[59]).toEqual(Array(7).fill("59"))
  }
})
