// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_plot.dart and dsh_ui_fullscreen_plot.dart. See THIRD_PARTY_NOTICES.md.
import { Maximize2 } from "lucide"
import { tr } from "./i18n"
import { el, iconButton, modal } from "./ui"
import { chartFigure, chartTable, color, legend, plotFrame, plotText, svg } from "./dshUIChartCore"
import type { Data } from "./dshUIFields"
import { at, plotModel, range, sample, span, within, type Plot, type Range, type Viewport } from "./dshUIPlotModel"
import { plotZoom } from "./dshUIPlotZoom"
import "./dshUIPlot.css"

const left = 78,
  top = 10,
  width = 380,
  height = 240
const unit = (v: number, r: Range) => (v - r[0]) / span(r)
const yOf = (v: number, r: Range) => (1 - Math.max(-2, Math.min(3, unit(v, r)))) * height

function ticks(r: Range, segments: number) {
  const target = span(r) / segments
  const mag = 10 ** Math.floor(Math.log10(target))
  const step = [1, 2, 2.5, 5, 10].map(m => mag * m).find(n => n >= target * (1 - 1e-12))
  const result = new Map<number, string>()
  if (!step || !Number.isFinite(step)) return result
  const first = Math.ceil(r[0] / step - 1e-9)
  for (let i = 0; i < 64; i++) {
    const n = (first + i) * step
    if (n > r[1] + step * 1e-9 || !Number.isFinite(n)) break
    const digits = Math.max(
      1,
      Math.min(17, Math.floor(Math.log10(Math.abs(n))) - Math.floor(Math.log10(step)) + 3),
    )
    const number = Number(n.toPrecision(digits))
    const label = String(Number.isFinite(number) ? number : n)
    result.set(n, label.length > 9 && digits <= 5 ? n.toExponential(digits - 1) : label)
  }
  return result
}

function grid(view: Viewport) {
  const group = svg("g", {})
  let edge = -Infinity
  for (const [value, label] of ticks(view.x, 5)) {
    const x = left + width * unit(value, view.x)
    group.append(
      svg("line", {
        x1: x,
        x2: x,
        y1: top,
        y2: top + height,
        stroke: value === 0 ? "var(--muted)" : "var(--line)",
      }),
    )
    const half = label.length * 3.8
    const center = Math.max(half, Math.min(left + width + 40 - half, x))
    if (center - half > edge + 6) {
      group.append(plotText(center, top + height + 19, label))
      edge = center + half
    }
  }
  for (const [value, label] of ticks(view.y, 4)) {
    const y = top + yOf(value, view.y)
    const tick = plotText(left - 7, y + 4, label, "end")
    if (label.length > 9) {
      tick.setAttribute("textLength", "68")
      tick.setAttribute("lengthAdjust", "spacingAndGlyphs")
    }
    group.append(
      svg("line", {
        x1: left,
        x2: left + width,
        y1: y,
        y2: y,
        stroke: value === 0 ? "var(--muted)" : "var(--line)",
      }),
      tick,
    )
  }
  return group
}

function paths(view: Viewport, i: number, samples: Plot["initial"], shade: boolean) {
  const line: string[] = [],
    fill: string[] = []
  const base = within(0, view.y) ? yOf(0, view.y) : height
  let previous: number | null = null,
    last = ""
  function close() {
    if (shade && previous != null) fill.push("L" + last + " " + base + "Z")
    previous = null
  }
  for (const { x, ys } of samples) {
    const y = ys[i]
    if (y === null || (previous != null && Math.abs(y - previous) / span(view.y) > 4)) close()
    if (y === null) continue
    last = (width * unit(x, view.x)).toFixed(2)
    const point = last + " " + yOf(y, view.y).toFixed(2)
    line.push((previous == null ? "M" : "L") + point)
    if (shade) {
      if (previous == null) fill.push("M" + last + " " + base)
      fill.push("L" + point)
    }
    previous = y
  }
  close()
  const group = svg("g", {})
  if (shade) group.append(svg("path", { d: fill.join(""), fill: color(i), opacity: 0.12 }))
  group.append(
    svg("path", {
      d: line.join(""),
      fill: "none",
      stroke: color(i),
      "stroke-width": 2,
      "stroke-linejoin": "round",
    }),
  )
  return group
}

function draw(model: Plot, view: Viewport, samples: Plot["initial"]) {
  const layer = svg("svg", { x: left, y: top, overflow: "hidden" })
  layer.style.width = width + "px"
  layer.style.height = height + "px"
  model.curves.forEach((_, i) => layer.append(paths(view, i, samples, model.curves.length === 1)))
  for (const points of [model.scatter, model.marks]) {
    const mark = points === model.marks
    for (const { x, y, label } of points) {
      if (!within(x, view.x) || !within(y, view.y)) continue
      const cx = width * unit(x, view.x),
        cy = yOf(y, view.y)
      layer.append(svg("circle", { cx, cy, r: mark ? 4.5 : 3, fill: color(mark ? 5 : 4) }))
      if (label) {
        const half = Array.from(label).length * 6
        layer.append(plotText(Math.max(half, Math.min(width - half, cx)), cy < 21 ? cy + 18 : cy - 9, label))
      }
    }
  }
  return layer
}

function surface(model: Plot, dialog?: HTMLDialogElement) {
  const expanded = !!dialog
  const { scroll, plot } = plotFrame(left + width + 40, top + height + 30)
  plot.style.minWidth = "0"
  scroll.setAttribute("aria-label", tr("函数图像"))
  const controls = el("div", "dsh-ui-plot-controls")
  const labels = el("div", "dsh-ui-legend")
  model.curves.forEach(({ name }, i) => labels.append(legend(name, i)))
  if (model.scatter.length) labels.append(legend(tr("散点值"), 4))
  if (model.marks.length) labels.append(legend(tr("标注点"), 5))
  controls.append(el("strong", "", model.xLabel + " · " + model.yLabel))
  const hint = expanded ? tr("拖动平移，双指或滚轮缩放，点按读数。") : tr("点按读数，展开后可平移和缩放。")
  const output = el("output", "dsh-ui-plot-readout", hint)
  const drawing = svg("g", {})
  const cursor = svg("g", {})
  const zone = svg("rect", { x: left, y: top, width, height, fill: "transparent" })
  plot.append(drawing, cursor, zone)
  let view = model.home
  function read(fraction: number) {
    if (!Number.isFinite(fraction)) return
    fraction = Math.max(0, Math.min(1, fraction))
    const x = at(view.x, fraction),
      cx = left + width * fraction
    const values = [model.xLabel + " = " + x]
    cursor.replaceChildren(
      svg("line", {
        x1: cx,
        x2: cx,
        y1: top,
        y2: top + height,
        stroke: "var(--muted)",
        "stroke-dasharray": "3 3",
      }),
    )
    for (const [i, curve] of model.curves.entries()) {
      const y = curve.value(x)
      values.push(curve.name + " = " + (y ?? "—"))
      if (y != null && within(y, view.y))
        cursor.append(svg("circle", { cx, cy: top + yOf(y, view.y), r: 4, fill: color(i) }))
    }
    output.textContent = values.join(" · ")
  }
  let cache: { domain: Range; samples: Plot["initial"] } | undefined
  function resample() {
    if (!expanded) return model.initial
    const pixels = zone.getBoundingClientRect().width
    // Reuse the overscan during a drag while samples are at most 1.5 pixels apart.
    if (
      view !== model.home &&
      cache &&
      view.x[0] >= cache.domain[0] &&
      view.x[1] <= cache.domain[1] &&
      span(cache.domain) / (cache.samples.length - 1) <= (span(view.x) / pixels) * 1.5
    )
      return cache.samples
    const half = span(view.x) / 2
    const domain = range([view.x[0] - half, view.x[1] + half]) ?? view.x
    const samples = sample(model.curves, domain, Math.max(64, Math.min(1600, Math.round(2 * pixels))))
    cache = { domain, samples }
    return samples
  }
  function show(next: Viewport) {
    view = next
    cursor.replaceChildren()
    output.textContent = hint
    // Keep the pointer target mounted while the fingers move.
    drawing.replaceChildren(grid(view), draw(model, view, resample()))
  }
  const panel = el("div", "dsh-ui-functions")
  panel.append(controls, scroll, output, labels)
  if (dialog) {
    panel.classList.add("dsh-ui-chart")
    dialog.append(panel)
    plotZoom(controls, scroll, zone, model.home, show, read)
  } else {
    const expand = iconButton(tr("展开函数图像"), Maximize2)
    expand.onclick = () => {
      const card = panel.closest(".dsh-ui-card")
      if (!card?.isConnected) return
      const dialog = modal(tr("函数图像"))
      card.append(dialog)
      dialog.classList.add("dsh-ui-plot-dialog")
      dialog.showModal()
      surface(model, dialog)
    }
    controls.append(expand)
    function inspect(e: PointerEvent) {
      const box = zone.getBoundingClientRect()
      read((e.clientX - box.left) / box.width)
    }
    zone.onpointerdown = zone.onpointermove = inspect
    show(model.home)
  }
  return panel
}

export function plot(raw: Data, data: unknown) {
  const model = plotModel(raw, data)
  const content: Element[] = [surface(model)]
  if (model.skipped) content.push(el("small", "", tr("图中已略过无效数据。")))
  return chartFigure(raw, "plot", tr("函数图像"), content, () => {
    const curves = model.curves.map(c => c.name)
    const columns = [tr("类型"), model.xLabel, ...curves]
    const rows: (string | number | null)[][] = []
    const hasPoints = model.scatter.length || model.marks.length
    if (hasPoints) columns.push(model.yLabel)
    if (curves.length)
      for (const { x, ys } of model.initial) rows.push([tr("初始采样"), x, ...ys, ...(hasPoints ? [null] : [])])
    for (const { x, y } of model.scatter) rows.push([tr("散点值"), x, ...curves.map(() => null), y])
    for (const { x, y, label } of model.marks) rows.push([label || tr("标注点"), x, ...curves.map(() => null), y])
    return chartTable(tr("函数图像"), columns, rows)
  })
}
