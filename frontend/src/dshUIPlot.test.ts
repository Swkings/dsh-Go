// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import { assistantMarkdown, disposeCards } from "./dshUI"
import { plotModel } from "./dshUIPlotModel"
import { applyLanguage } from "./i18n"

vi.mock("./api", () => ({ api: {} }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

afterEach(async () => {
  vi.restoreAllMocks()
  document.body.replaceChildren()
  await applyLanguage("zh")
})

function draw(raw: object) {
  return assistantMarkdown("~~~dsh-ui\n" + JSON.stringify({ type: "plot", ...raw }) + "\n~~~")
}

async function table(view: Element) {
  const details = view.querySelector<HTMLDetailsElement>(".dsh-ui-chart-data")!
  const opened = new Promise(resolve => details.addEventListener("toggle", resolve, { once: true }))
  details.open = true
  await opened
  return [...details.querySelectorAll("tr")].map(row => [...row.cells].map(c => c.textContent))
}

// Matches the live plot and the parabola in dsh_ui_{live,fullscreen}_test.dart.
it("samples all valid formulas in one plot and leaves out-of-domain values empty", async () => {
  const raw = {
    v: 2,
    data: { k: 2 },
    x: [0, 10],
    fn: ["k*x", { fn: "x^2", x: [0, 5], name: "sq" }, "nonsense("],
    marks: [{ x: 5, y: 25, label: "P" }],
  }
  const model = plotModel(raw, raw.data)
  expect(model.home.y[0]).toBeLessThan(0)
  expect(model.home.y[1]).toBeGreaterThan(25)
  const view = draw(raw)
  expect(view.querySelector("figcaption")?.textContent).toBe("函数图像")
  expect(view.querySelectorAll("path[stroke][fill=none]")).toHaveLength(2)
  expect(view.querySelector(".dsh-ui-chart")?.textContent).toContain("图中已略过无效数据。")
  expect(view.querySelector("table")).toBeNull()
  const rows = await table(view)
  expect(rows).toHaveLength(163)
  expect(rows[0]).toEqual(["类型", "x", "k*x", "sq", "y"])
  expect(rows[1].slice(1, 4)).toEqual(["0", "0", "0"])
  expect(rows[81].slice(1, 4)).toEqual(["5", "10", "25"])
  expect(rows[161].slice(1, 4)).toEqual(["10", "20", "—"])
  expect(rows[162]).toEqual(["P", "5", "—", "—", "25"])
})

it("honors shorthand and explicit domains, endpoints and aliases", () => {
  expect(plotModel({ y: "x^2", domain: [-3, 3] }, {}).initial.at(-1)).toEqual({ x: 3, ys: [9] })
  const { curves, home } = plotModel(
    {
      fns: [{ y: "k*x^2" }, { expr: "x", domain: [0, 2] }],
      x: [-2, 2],
      y: [1, 8],
    },
    { k: 2 },
  )
  expect(home.y).toEqual([1, 8])
  expect(curves[0].value(10)).toBe(200)
  expect(curves[0].value(-0.5)).toBe(0.5)
  expect(curves[1].value(1.5)).toBe(1.5)
  expect(curves[1].value(3)).toBeNull()
  expect(curves[1].value(-1)).toBeNull()
  expect(
    draw({ type: "stack", data: { v: 2 }, children: [{ type: "plot", functions: "data.v*x" }] }).querySelector(
      "figure",
    ),
  ).toBeTruthy()
})

it("keeps the exact scatter and marked values in a points-only plot, masking and escaping labels", async () => {
  await applyLanguage("en")
  const name = "<img src=x>"
  const view = draw({
    points: [[1, 2.123456789], { x: 3, y: 4 }, ["4", 5]],
    marks: [{ x: 0, y: 1, label: name }],
    xLabel: "t",
    yLabel: "v",
    caption: "password=fictional",
  })
  const chart = view.querySelector(".dsh-ui-chart")!
  expect(chart.querySelector("figcaption")?.textContent).toBe("Function plot")
  expect(chart.querySelectorAll("circle")).toHaveLength(3)
  expect(chart.querySelector("img")).toBeNull()
  expect(chart.textContent).not.toContain("fictional")
  expect(chart.textContent).toContain(name)
  expect(await table(view)).toEqual([
    ["Kind", "t", "v"],
    ["Data point", "1", "2.123456789"],
    ["Data point", "3", "4"],
    [name, "0", "1"],
  ])
})

it("does not connect gaps or jumps greater than four visible heights, including the shaded area", () => {
  for (const fn of ["if(x==0,sqrt(-1),1)", "if(x<0,-10,10)"]) {
    const chart = draw({ fn, yRange: [-2, 2] })
    const paths = [...chart.querySelectorAll(".dsh-ui-plot path")]
    expect(paths).toHaveLength(2)
    for (const path of paths) expect(path.getAttribute("d")!.match(/M/g)).toHaveLength(2)
  }
  const { home } = plotModel({ fn: "1/x", x: [-0.999999, 1.000001] }, {})
  expect(home.y[1]).toBeLessThan(100)
})

it("preserves source for excess items, invalid formulas, actions and unsupported bindings", () => {
  for (const raw of [
    {},
    { fn: "data.value=1" },
    { fn: "globalThis.invalid()" },
    { fn: "x".padEnd(257) },
    { fn: Array(5).fill("x") },
    { points: Array(201).fill([0, 1]) },
    { marks: Array(9).fill({ x: 0, y: 1 }) },
    { fn: "x", action: "submit" },
    { fn: "x", bind: "data.k" },
    { fn: "k", calc: { k: "2" } },
    { fn: "x", data: [] },
    { type: "stack", children: [{ type: "plot", fn: "x", data: { k: 2 } }] },
    { type: "metric", label: "x", value: 2, data: { k: 2 } },
  ]) {
    const view = draw(raw)
    expect(view.querySelector(".dsh-ui-card")).toBeNull()
    expect(view.querySelector("pre code")?.textContent?.trim()).toBe(JSON.stringify({ type: "plot", ...raw }))
  }
  const exact = draw({
    fn: Array(4).fill("x"),
    points: Array(200).fill([0, 1]),
    marks: Array(8).fill({ x: 0, y: 1 }),
  })
  expect(exact.querySelectorAll("circle")).toHaveLength(208)
})

function pointer(zone: SVGRectElement) {
  return (type: string, x: number, y = 100, pointerId = 1) => {
    zone.dispatchEvent(
      new PointerEvent("pointer" + type, { pointerId, clientX: x, clientY: y, pointerType: "touch" }),
    )
  }
}

function expand(raw: object) {
  const view = draw(raw)
  document.body.append(view)
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.dispatchEvent(new Event("close"))
  }
  vi.spyOn(SVGElement.prototype, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 400, 200))
  const inline = view.querySelector<SVGRectElement>(".dsh-ui-plot rect")!
  view.querySelector<HTMLButtonElement>(".dsh-ui-plot-controls button")!.click()
  const dialog = document.querySelector("dialog")!
  const zone = dialog.querySelector("rect")!
  zone.setPointerCapture = vi.fn()
  const control = (key: string) => dialog.querySelector<HTMLButtonElement>('button[aria-label="' + key + '"]')!
  const read = () => dialog.querySelector("output")!.textContent
  const path = () => dialog.querySelector("path[stroke]")!.getAttribute("d")
  return { view, inline, dialog, zone, control, read, path, touch: pointer(zone) }
}

it("reads at the pointer, zooms around a point, resamples beyond the original range and resets", () => {
  const { view, inline, dialog, zone, control, read, path, touch } = expand({
    fn: ["x^2", { fn: "x", domain: [0, 2] }],
    x: [-2, 2],
    yRange: [-5, 5],
  })
  pointer(inline)("down", 201)
  expect(view.querySelector("output")?.textContent).toContain("x^2 = 0.000")
  const original = path()
  expect(original?.match(/L/g)).toHaveLength(799)
  expect(control("恢复初始范围").disabled).toBe(true)
  control("缩小图像").click()
  expect(path()).not.toBe(original)
  touch("down", 350)
  touch("up", 350)
  expect(read()).toBe("x = 3 · x^2 = 9 · x = —")
  zone.dispatchEvent(new WheelEvent("wheel", { deltaY: -300, clientX: 350, clientY: 100 }))
  touch("down", 350)
  touch("up", 350)
  expect(read()).toContain("x = 3 ")
  control("恢复初始范围").click()
  expect(path()).toBe(original)
  const scroller = dialog.querySelector(".dsh-ui-plot")!
  scroller.dispatchEvent(new KeyboardEvent("keydown", { key: "+" }))
  expect(path()).not.toBe(original)
  scroller.dispatchEvent(new KeyboardEvent("keydown", { key: "0" }))
  expect(path()).toBe(original)
  control("关闭").click()
  expect(document.querySelector("dialog")).toBeNull()
})

it("removes the expanded plot with its message and closes it on chat suspension", () => {
  const { view, dialog } = expand({ fn: "x" })
  expect(dialog.closest(".dsh-ui-card")).toBe(view.querySelector(".dsh-ui-card"))
  disposeCards(view)
  expect(document.querySelector("dialog")).toBeNull()
})

it("zooms x alone for a horizontal pinch, then pans with one finger without losing the pointer target", () => {
  const { dialog, zone, touch, read } = expand({ fn: "x", x: [-2, 2], yRange: [-4, 4] })
  const ticks = () => [...dialog.querySelectorAll("text[text-anchor=end]")].map(t => t.textContent)
  const before = ticks()
  touch("down", 150)
  touch("down", 250, 100, 2)
  touch("move", 100)
  touch("move", 300, 100, 2)
  touch("up", 300, 100, 2)
  touch("up", 100)
  expect(ticks()).toEqual(before)
  touch("down", 300)
  touch("up", 300)
  expect(read()).toBe("x = 0.5 · x = 0.5")
  touch("down", 200)
  touch("move", 300)
  touch("up", 300)
  touch("down", 200)
  touch("up", 200)
  expect(read()).toBe("x = -0.5 · x = -0.5")
  expect(dialog.querySelector("rect")).toBe(zone)
})

it("keeps flat, thin and wide finite views drawable through repeated zoom and drag", () => {
  for (const raw of [
    { fn: "sin(x)^2+cos(x)^2" },
    { fn: "1e20" },
    { fn: "1", yRange: [1, 1.0000000000000004] },
    { fn: "x", x: [0, 1e308] },
    { fn: "1", x: [Number.MAX_VALUE * 0.0096, Number.MAX_VALUE] },
    { fn: "x", x: [0, 1e-322] },
  ]) {
    const { dialog, control, touch } = expand(raw)
    for (let n = 0; n < 4; n++) control("放大图像").click()
    touch("down", 200)
    touch("move", 300, 140)
    touch("up", 300, 140)
    expect(dialog.querySelector(".dsh-ui-plot")?.outerHTML).not.toMatch(/NaN|Infinity/)
    control("关闭").click()
  }
})
