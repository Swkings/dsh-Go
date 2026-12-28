// @vitest-environment jsdom
import { expect, it } from "vitest"
import { assistantMarkdown } from "./dshUI"

function draw(kind: string, source: object) {
  return assistantMarkdown("~~~dsh-ui\n" + JSON.stringify({ type: "chart", kind, ...source }) + "\n~~~")
}
async function table(view: HTMLElement) {
  const details = view.querySelector<HTMLDetailsElement>(".dsh-ui-chart-data")!
  const ready = new Promise(resolve => details.addEventListener("toggle", resolve, { once: true }))
  details.open = true
  await ready
  return [...details.querySelectorAll("tbody tr")].map(row => [...row.children].map(col => col.textContent))
}

it("uses the original percentage rules and keeps days inclusive for date-only ranges", async () => {
  const view = draw("timeline", {
    tasks: [
      { name: "plan", from: "2026年12月3日", due: "2026-12-01", done: "1%" },
      { name: "build", start: "2026/12/4", duration: 2, percent: 1 },
      { label: "review", date: "2026.12.6" },
    ],
  })
  expect(await table(view)).toEqual([
    ["plan", "", "2026-12-01", "2026-12-03", "1%"],
    ["build", "", "2026-12-04", "2026-12-05", "100%"],
    ["review", "", "2026-12-06", "里程碑", "—"],
  ])
  expect(view.querySelectorAll("rect[transform]")).toHaveLength(1)
  expect(view.querySelector(".dsh-ui-plot")?.textContent).toContain("2026-12-06")
})

it("retains local time and normalises midnight on a mixed schedule", async () => {
  const view = draw("gantt", {
    tasks: [
      { title: "late", start: "2026-01-01T19:00+08:00", end: "2026-01-01 24:00", group: "A" },
      { name: "next", date: "2026-01-02", days: 0.5 },
    ],
  })
  expect(await table(view)).toEqual([
    ["late", "A", "2026-01-01 19:00:00", "2026-01-02 00:00:00", "—"],
    ["next", "", "2026-01-02 00:00:00", "2026-01-02 12:00:00", "—"],
  ])
})

it("does not divide by zero in funnel conversion rates", async () => {
  const view = draw("funnel", {
    stages: [["Visits", 42], { name: "Sales", count: 21 }, ["None", 0], ["Gap", 7]],
  })
  expect(await table(view)).toEqual([
    ["Visits", "42", "—"],
    ["Sales", "21", "50%"],
    ["None", "0", "0%"],
    ["Gap", "7", "—"],
  ])
  expect(view.querySelector("svg")!.outerHTML).not.toMatch(/Infinity|NaN/)
})
it("accepts series and waterfall totals with and without an explicit new value", async () => {
  const view = draw("bridge", {
    steps: [
      ["Start", 10],
      { label: "down", amount: -5 },
      { label: "sum", total: true },
      { label: "reset", type: "total", value: 15 },
      ["up", 5],
    ],
  })
  expect(await table(view)).toEqual([
    ["Start", "10", "10"],
    ["down", "-5", "5"],
    ["sum", "合计", "5"],
    ["reset", "合计", "15"],
    ["up", "5", "20"],
  ])
  expect(await table(draw("waterfall", { categories: ["A", "B"], series: [{ values: [4, -2] }] }))).toEqual([
    ["A", "4", "4"],
    ["B", "-2", "2"],
  ])
})
it.each(["2027-02-29", "2026-01-31 24:01", "2026-00-01"])(
  "keeps invalid dates visible as source (%s)",
  date => {
    expect(draw("schedule", { tasks: [{ date }] }).querySelector("pre code")).toBeTruthy()
  },
)
it("keeps unsupported formulas and excess rows in the original code", () => {
  for (const view of [
    draw("gantt", { tasks: Array(41).fill({ date: "2026-01-01" }) }),
    draw("funnel", { stages: Array(13).fill(["long", 1]) }),
    draw("waterfall", {
      steps: [
        ["a", 1],
        ["b", { "=": "data.b()" }],
      ],
    }),
  ])
    expect(view.querySelector("figure")).toBeNull()
})

it("shows missing formula results as gaps and reports the incomplete data", async () => {
  const view = draw("waterfall", { steps: [["a", 1], ["b", { "=": "data.b" }]] })
  expect(view.querySelector(".dsh-ui-incomplete")).not.toBeNull()
  expect((await table(view))[1]).toEqual(["b", "—", "1"])
})

it("keeps chart data arrays distinct from calc inputs", async () => {
  expect(
    await table(
      draw("funnel", {
        data: [
          ["A", 8],
          ["B", 2],
        ],
      }),
    ),
  ).toEqual([
    ["A", "8", "—"],
    ["B", "2", "25%"],
  ])
  expect(draw("funnel", { data: [["A", 3]], calc: { sum: 2 } }).querySelector("figure")).toBeNull()
})
