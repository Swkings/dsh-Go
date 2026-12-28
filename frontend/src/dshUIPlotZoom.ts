// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_fullscreen_plot.dart. See THIRD_PARTY_NOTICES.md.
import { Minus, Plus, RotateCcw } from "lucide"
import { tr } from "./i18n"
import { iconButton } from "./ui"
import { at, range, span, type Range, type Viewport } from "./dshUIPlotModel"

type Point = { x: number; y: number }

function axis(view: Range, home: Range, start: number, end: number, scale: number) {
  if (start === end && scale === 1) return view
  const anchor = at(view, start)
  const original = span(home)
  const most = Math.max(Math.min(original * 1e4, 1e300), original)
  const least = Math.min(Math.max(original * 1e-6, Math.abs(anchor) * 1e-9), original) || original
  const width = Math.min(most, Math.max(least, span(view) * scale))
  return range([anchor - end * width, anchor + (1 - end) * width])
}

function gesture([a, b = a]: Point[]) {
  const dx = Math.abs(a.x - b.x),
    dy = Math.abs(a.y - b.y)
  return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2, dx, dy, distance: Math.hypot(dx, dy) }
}

// Only the expanded view claims the wheel and single-finger drags. The chat
// itself must still scroll when a plot fills a phone's viewport.
export function plotZoom(
  controls: HTMLElement,
  scroll: HTMLElement,
  zone: SVGRectElement,
  home: Viewport,
  draw: (view: Viewport) => void,
  read: (fraction: number) => void,
) {
  let view = home
  const reset = iconButton(tr("恢复初始范围"), RotateCcw)
  const minus = iconButton(tr("缩小图像"), Minus)
  const plus = iconButton(tr("放大图像"), Plus)
  controls.append(minus, plus, reset)
  function show(next: Viewport) {
    view = next
    reset.disabled = view === home
    draw(view)
  }
  function move(from: Viewport, start: Point, end: Point, sx = 1, sy = sx) {
    const x = axis(from.x, home.x, start.x, end.x, sx)
    const y = axis(from.y, home.y, start.y, end.y, sy)
    if (x && y) show({ x, y })
  }
  const center = { x: 0.5, y: 0.5 }
  minus.onclick = () => move(view, center, center, 2)
  plus.onclick = () => move(view, center, center, 0.5)
  reset.onclick = zone.ondblclick = () => show(home)
  scroll.onkeydown = e => {
    if (e.altKey || e.ctrlKey || e.metaKey) return
    switch (e.key) {
      case "+":
      case "=":
        plus.click()
        break
      case "-":
        minus.click()
        break
      case "0":
        reset.click()
        break
      case "ArrowLeft":
        move(view, center, { x: 0.6, y: 0.5 })
        break
      case "ArrowRight":
        move(view, center, { x: 0.4, y: 0.5 })
        break
      case "ArrowUp":
        move(view, center, { x: 0.5, y: 0.4 })
        break
      case "ArrowDown":
        move(view, center, { x: 0.5, y: 0.6 })
        break
      default:
        return
    }
    e.preventDefault()
  }
  function relative(p: Point) {
    const r = zone.getBoundingClientRect()
    return { x: (p.x - r.left) / r.width, y: (r.bottom - p.y) / r.height }
  }
  zone.onwheel = e => {
    e.preventDefault()
    const focus = relative({ x: e.clientX, y: e.clientY })
    move(view, focus, focus, Math.exp(e.deltaY / 400))
  }

  const pointers = new Map<number, Point>()
  let from: Viewport, start: ReturnType<typeof gesture>, moved: boolean
  function begin() {
    from = view
    start = gesture([...pointers.values()])
    moved = pointers.size > 1
  }
  zone.onpointerdown = e => {
    if (e.button !== 0 || pointers.size >= 2) return
    zone.setPointerCapture(e.pointerId)
    pointers.set(e.pointerId, { x: e.clientX, y: e.clientY })
    begin()
  }
  zone.onpointermove = e => {
    if (!pointers.has(e.pointerId)) {
      if (!pointers.size && e.pointerType === "mouse") read(relative({ x: e.clientX, y: e.clientY }).x)
      return
    }
    pointers.set(e.pointerId, { x: e.clientX, y: e.clientY })
    const now = gesture([...pointers.values()])
    if (!moved && Math.hypot(now.x - start.x, now.y - start.y) < 3) return
    moved = true
    let sx = 1,
      sy = 1
    if (start.distance && now.distance) {
      const angle = Math.atan2(start.dy, start.dx)
      if (angle < Math.PI / 6) sx = start.dx / now.dx
      else if (angle > Math.PI / 3) sy = start.dy / now.dy
      else sx = sy = start.distance / now.distance
    }
    if (Number.isFinite(sx) && Number.isFinite(sy)) move(from, relative(start), relative(now), sx, sy)
  }
  zone.onpointerup =
    zone.onpointercancel =
    zone.onlostpointercapture =
      e => {
        if (!pointers.delete(e.pointerId)) return
        if (pointers.size) {
          begin()
          moved = true
        } else if (!moved && e.type === "pointerup") read(relative({ x: e.clientX, y: e.clientY }).x)
      }
  show(home)
}
