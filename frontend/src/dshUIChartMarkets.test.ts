// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import { assistantMarkdown } from "./dshUI"
import { applyLanguage } from "./i18n"

vi.mock("./api", () => ({ api: {} }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

afterEach(async () => {
  await applyLanguage("zh")
})

function draw(raw: object) {
  return assistantMarkdown("~~~dsh-ui\n" + JSON.stringify({ type: "chart", ...raw }) + "\n~~~")
}

async function values(view: Element) {
  const details = view.querySelector<HTMLDetailsElement>(".dsh-ui-chart-data")!
  const opened = new Promise(resolve => details.addEventListener("toggle", resolve, { once: true }))
  details.open = true
  await opened
  return [...details.querySelectorAll("tr")].map(row => [...row.cells].map(c => c.textContent))
}

it.each(["boxplot", "box", "boxPlot", "whisker"])(
  "interpolates samples and uses supplied quartiles in %s",
  async kind => {
    const view = draw({
      kind,
      unit: "分",
      categories: ["A", "B"],
      boxes: [
        { label: "一班", values: [30, 2, 3, 4, 5, 6, 7, 8, 9, 1] },
        { low: 2, p25: 4, q2: 6, p75: 7, whiskerHigh: 9, outliers: [12] },
      ],
    })
    expect(view.querySelector("figcaption")?.textContent).toBe("箱线图 · 分")
    expect(view.querySelectorAll("svg g rect")).toHaveLength(2)
    expect(view.querySelectorAll("svg g circle")).toHaveLength(2)
    expect(view.querySelector("table")).toBeNull()
    const [, samples, provided] = await values(view)
    expect(samples).toEqual([
      "一班",
      "1",
      "3.25",
      "5.5",
      "7.75",
      "9",
      "1",
      "30",
      "10",
      "30, 2, 3, 4, 5, 6, 7, 8, 9, 1",
    ])
    expect(provided).toEqual(["B", "2", "4", "6", "7", "9", "1", "12", "—", "—"])
    expect(view.querySelector(".dsh-ui-source code")?.textContent).toContain('"values":[30,2,3')
  },
)

it("draws horizontal ranges in sorted order without rewriting the supplied five numbers", async () => {
  const view = draw({
    kind: "whisker",
    direction: "horizontal",
    groups: [
      { name: "x", whiskerLow: 9, lowerQuartile: 4, med: 6, upperQuartile: 7, upper: 2 },
      { name: "y", values: [] },
    ],
  })
  expect(view.querySelectorAll("svg g")).toHaveLength(1)
  expect(view.querySelector("svg g")?.getAttribute("transform")).toContain("matrix(0 1 1 0")
  expect(view.querySelector("svg title")?.textContent).toContain("下须 2")
  expect(view.textContent).toContain("图中五数已排序")
  expect(view.textContent).toContain("图中已略过无效数据")
  expect((await values(view))[1].slice(1, 6)).toEqual(["9", "4", "6", "7", "2"])
  for (const spec of [{ values: [1, 3] }, { series: { data: [1, 3] } }, { data: [1, 3] }]) {
    const plot = draw({ kind: "box", horizontal: "true", ...spec })
    expect((await values(plot))[1].slice(1, 6)).toEqual(["1", "1.5", "2", "2.5", "3"])
  }
})

it("limits derived outlier marks without losing the count or values", async () => {
  const view = draw({ kind: "box", boxes: [...Array(1000).fill(0), ...Array(300).fill(31)] })
  expect(view.querySelectorAll("svg circle")).toHaveLength(200)
  const row = (await values(view))[1]
  expect(row[6]).toBe("300")
  expect(row[7]?.split(", ")).toHaveLength(300)
  expect(row[8]).toBe("1300")
})

it.each(["candlestick", "candle", "kline", "ohlc"])(
  "plots %s prices and volumes on separate scales",
  async kind => {
    const view = draw({
      kind,
      unit: "元",
      candles: [
        { t: "2026-12-01", o: 10, h: 12, l: 9, c: 11, v: "1,200" },
        ["2026-12-02", 11, 11.5, 10, 10.5, 900],
        { time: "2026-12-03", open: 10.5, high: 13, low: 10.2, close: 12.6, volume: 2100 },
      ],
    })
    expect(view.querySelector("figcaption")?.textContent).toBe("K 线图 · 元")
    expect(view.querySelectorAll("svg g line")).toHaveLength(3)
    const bodies = [...view.querySelectorAll("svg g rect:first-of-type")]
    expect(bodies.map(r => r.getAttribute("fill"))).toEqual(["var(--danger)", "var(--good)", "var(--danger)"])
    const volumes = [...view.querySelectorAll("svg g rect[fill-opacity]")]
    expect(Number(volumes[0].getAttribute("height")) / Number(volumes[2].getAttribute("height"))).toBeCloseTo(
      1200 / 2100,
    )
    expect(view.querySelector("svg")?.textContent).toContain("12/1")
    expect(await values(view)).toEqual([
      ["时间", "开盘", "最高", "最低", "收盘", "涨跌幅", "成交量"],
      ["2026-12-01", "10", "12", "9", "11", "+10%", "1200"],
      ["2026-12-02", "11", "11.5", "10", "10.5", "−4.55%", "900"],
      ["2026-12-03", "10.5", "13", "10.2", "12.6", "+20%", "2100"],
    ])
  },
)

it("covers open and close with the wick, shows unchanged candles and keeps raw high and low", async () => {
  const view = draw({
    kind: "candle",
    up: "green",
    categories: ["x", "y"],
    ohlc: [[1, 2, 2, 3], [0, 0, 0, 0], ["z", 1, 2, 1, 2], ["invalid"]],
  })
  expect(view.textContent).toContain("表格保留原值")
  const bodies = [...view.querySelectorAll("svg g rect")]
  expect(bodies.map(r => r.getAttribute("fill"))).toEqual(["var(--good)", "var(--muted)", "var(--good)"])
  expect(bodies[1].getAttribute("height")).toBe("1")
  expect(view.querySelector("svg title")?.textContent).toContain("最高 3 · 最低 1")
  const rows = await values(view)
  expect(rows[1]).toEqual(["x", "1", "2", "2", "3", "+200%"])
  expect(rows[3]).toEqual(["z", "1", "2", "1", "2", "—"])
})

it("distinguishes seconds and preserves untrusted literal labels", async () => {
  await applyLanguage("en")
  const dates = ["2026-12-01 09:30:00", "2026-12-01 09:30:30"]
  const view = draw({
    kind: "ohlc",
    data: dates.map(date => ({ date, open: 1, high: 2, low: 1, close: 1.0000001234, vol: 0 })),
  })
  expect(view.querySelector("figcaption")?.textContent).toBe("Candlestick chart")
  expect([...view.querySelectorAll("svg text")].slice(-2).map(n => n.textContent)).toEqual([
    "09:30:00",
    "09:30:30",
  ])
  expect((await values(view))[2]).toEqual([dates[1], "1", "2", "1", "1.0000001234", "0%", "0"])
  const caption = "<img src=x onerror=x>"
  const escaped = assistantMarkdown(
    '~~~dsh-ui\n{"type":"chart","kind":"box","caption":"' +
      caption +
      '","boxes":[{"name":"<script>x</script>","values":[1,2]},{"label":"to\\u006ben=sample","values":[0]}]}\n~~~',
  )
  const table = await values(escaped)
  expect(table[1][0]).toBe("<script>x</script>")
  expect(table[2][0]).toBe("token=••••••")
  expect(escaped.querySelector("script,image,img,a,foreignObject")).toBeNull()
  expect(escaped.querySelector("figure small")?.textContent).toBe(caption)
})

it("accepts full-sized groups and price histories with the last row reachable", async () => {
  const boxes = draw({ kind: "box", boxes: [Array(2000).fill(7), ...Array(19).fill([1])] })
  expect(boxes.querySelectorAll("svg g")).toHaveLength(20)
  expect((await values(boxes))[1][8]).toBe("2000")
  const bars = draw({ kind: "candle", data: Array.from({ length: 250 }, (_, i) => ["t" + i, 1, 2, 0, 1]) })
  expect(bars.querySelectorAll("svg g")).toHaveLength(250)
  expect((await values(bars))[250][0]).toBe("t249")
  expect(parseFloat(bars.querySelector("svg")!.style.minWidth)).toBeGreaterThan(1000)
})

it("preserves finite extreme values on the chart and in the data table", async () => {
  for (const view of [
    draw({ kind: "box", values: [-1e308, 1e308] }),
    draw({ kind: "kline", values: [[-1e308, 1e308, -1e308, 1e308]] }),
  ]) {
    expect(view.querySelector("svg")?.outerHTML).not.toMatch(/Infinity|NaN/)
    expect((await values(view))[1]).toContain("1e+308")
  }
})

it.each([
  { kind: "box", boxes: Array(21).fill([2]) },
  { kind: "box", values: Array(2001).fill(0) },
  { kind: "box", boxes: { min: 1, q1: 2, median: 3, q3: 4, max: 5, outliers: Array(201).fill(9) } },
  { kind: "box", series: [[null, "NaN", "Infinity"]] },
  { kind: "box", groups: [{ label: "x".repeat(25), values: [1, 2] }] },
  { kind: "candle", candles: Array(251).fill([1, 2, 0, 2]) },
  {
    kind: "kline",
    values: [
      [1, 2],
      [1, 2, 3, "lost"],
    ],
  },
])("keeps the complete fence for invalid or over-limit input (%#)", data => {
  const view = draw(data)
  expect(view.querySelector("figure")).toBeNull()
  expect(view.querySelector("pre code")?.textContent).toContain(JSON.stringify(data).slice(1, -1))
})
