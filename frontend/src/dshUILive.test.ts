// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import { assistantMarkdown } from "./dshUI"
import { cardTemplate, resolveCard } from "./dshUILive"
import { applyLanguage } from "./i18n"

vi.mock("./api", () => ({ api: {} }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

afterEach(async () => {
  await applyLanguage("zh")
})

const metric = (value: unknown) => ({ type: "metric", label: "amount", value })
const fence = (raw: object) => "~~~dsh-ui\n" + JSON.stringify(raw) + "\n~~~"
const draw = (raw: object) => assistantMarkdown(fence(raw))
const values = (body: HTMLElement) => [...body.querySelectorAll(".dsh-ui-metric strong")].map(v => v.textContent)

it("evaluates ordered calc values before formulas, bindings and plot sampling", () => {
  const card = {
    v: 2,
    type: "stack",
    data: { price: 5000, qty: 2 },
    calc: { total: "price*qty", half: "total/2" },
    children: [
      metric({ "=": "total", prefix: "¥", digits: 0 }),
      metric({ $: "data.half" }),
      { type: "plot", fn: "x*half", x: [0, 1], yRange: [0, 5000] },
    ],
  }
  const body = draw(card)
  expect(values(body)).toEqual(["¥10,000", "5000"])
  expect(body.querySelector(".dsh-ui-plot path[stroke]")?.getAttribute("d")).toMatch(/L380\.00 0\.00$/)
  expect(body.querySelector(".dsh-ui-source code")?.textContent?.trim()).toBe(JSON.stringify(card))
  expect(body.querySelector(".dsh-ui-incomplete")).toBeNull()
})

it("keeps raw numbers distinct from formatted objects and normalizes negative zero", () => {
  const specs = [
    { "=": "data.n * 1000", prefix: "¥", digits: 0 },
    { "=": "data.n" },
    { "=": "-0.001", digits: 1 },
    { "=": "12345.678", digits: 2, suffix: " kg" },
    { "=": "1.23", digits: 6 },
    { "=": "1.234", digits: 7, prefix: "a".repeat(13) },
  ]
  const view = { type: "stack", data: { n: 8.5 }, children: specs.map(metric) }
  const resolved = resolveCard(cardTemplate(view))
  expect((resolved.root.children as ReturnType<typeof metric>[]).map(row => row.value)).toEqual([
    "¥8,500",
    8.5,
    "0.0",
    "12,345.68 kg",
    "1.230000",
    "1.23",
  ])
})

it("resolves array and map paths but never inherited properties, nested bindings or data as code", () => {
  const data = { rows: [{ "item-name": 1 }], "0": 2, n: 3, nested: { "=": "1+1" }, ref: { $: "data.n" } }
  const { root } = resolveCard(
    cardTemplate({
      type: "table",
      data,
      rows: [
        [{ $: "data.rows[0].item-name" }, { $: "data.rows.0.item-name" }, { $: "data[0]" }],
        [{ $: "data.constructor" }, { $: "data.rows.length" }, { $: "data.__proto__.x" }],
        [{ $: "data.nested" }, { $: "data.ref" }, { $: "data.n", extra: 1 }],
      ],
    }),
  )
  expect(root.rows).toEqual([
    [1, 1, 2],
    ["—", "—", "—"],
    [data.nested, data.ref, { $: "data.n", extra: 1 }],
  ])
  const table = draw({ type: "table", columns: ["x"], data: { rows: [[3.123456789]] }, rows: { $: "data.rows" } })
  expect(table.querySelector("tbody td")?.textContent).toBe("3.123456789")
  const chart = draw({
    type: "chart",
    kind: "bar",
    data: { counts: [1, 2] },
    categories: ["a", "b"],
    values: { $: "data.counts" },
  })
  expect(chart.querySelector("figure")).not.toBeNull()
})

it("drops an undefined calculation even when its seed exists, preserving the other values", async () => {
  await applyLanguage("en")
  const body = draw({
    type: "row",
    data: { n: 7 },
    calc: { n: "1/0", m: "n+1" },
    children: [metric({ $: "data.n" }), metric({ "=": "m", prefix: "¥" }), metric({ "=": "if(1,2,missing)" })],
  })
  expect(values(body)).toEqual(["—", "—", "2"])
  expect(body.querySelector(".dsh-ui-incomplete")?.textContent).toBe(
    "Some values are missing or could not be calculated.",
  )
})

it("renders plain, masked data through the existing chat boundary without actions or nested code", () => {
  const label = "<img src=x onerror=alert(1)>"
  const source = fence({
    type: "stack",
    data: { secret: "token=example", label, code: fence(metric(10)) },
    children: [
      { type: "metric", label: { $: "data.label" }, value: { $: "data.secret" } },
      { type: "text", text: { $: "data.code" } },
    ],
  }).replace("token=", "token\\u003d")
  const body = assistantMarkdown(source)
  expect(values(body)).toEqual(["token=••••••"])
  expect(body.querySelector(".dsh-ui-metric small")?.textContent).toBe(label)
  expect(body.querySelector("img,script,a,[onclick]")).toBeNull()
  expect(body.querySelectorAll(".dsh-ui-card")).toHaveLength(1)
})

it("rejects over-budget declarations, bound component kinds, bound trees, raw actions and script syntax", () => {
  const calc = Object.fromEntries(Array.from({ length: 24 }, (_, i) => ["n" + i, "1"]))
  expect(values(draw({ ...metric({ "=": "n23" }), calc }))).toEqual(["1"])
  const data = { card: metric(2), kind: "metric", children: [metric(2)] }
  for (const raw of [
    { ...metric(1), calc: { ...calc, extra: "2" } },
    { ...metric(1), calc: { "n.x": "1" } },
    { ...metric(1), calc: { n: "data.count=1" } },
    {
      ...metric(1),
      data: {
        x: Array(65)
          .fill(0)
          .reduce(v => [v], 1),
      },
    },
    { ...metric(1), data, type: { $: "data.kind" } },
    { type: "row", data, children: { $: "data.children" } },
    { type: "row", data, children: [{ $: "data.card" }] },
    { ...metric(1), action: { $: "data.x" } },
    metric({ "=": "Math.pow(2,2)" }),
  ]) {
    const view = draw(raw)
    expect(view.querySelector(".dsh-ui-card")).toBeNull()
    expect(view.querySelector("pre code")?.textContent?.trim()).toBe(JSON.stringify(raw))
  }
})
