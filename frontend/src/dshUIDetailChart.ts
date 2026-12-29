import { ZoomIn, ZoomOut } from "lucide"
import type { Grid } from "./dshUICsv"
import { detailTable } from "./dshUIDetailTable"
import { tr } from "./i18n"
import { button, el, iconButton, setIconTitle } from "./ui"

function zoom(frame: HTMLElement, graph: HTMLElement) {
  const controls = el("div", "dsh-ui-zoom")
  const less = iconButton(tr("缩小图表"), ZoomOut)
  const more = iconButton(tr("放大图表"), ZoomIn)
  const reset = button("")
  controls.append(less, reset, more)
  let level = 1
  function scale(size: number, x = graph.clientWidth / 2, y = graph.clientHeight / 2) {
    const value = Math.min(4, Math.max(0.5, size))
    const ratio = value / level
    const left = (graph.scrollLeft + x) * ratio - x
    const top = (graph.scrollTop + y) * ratio - y
    graph.style.setProperty("--detail-scale", String(value))
    graph.scrollLeft = left
    graph.scrollTop = top
    level = value
    less.disabled = level === 0.5
    more.disabled = level === 4
    reset.textContent = Math.round(level * 100) + "%"
    setIconTitle(reset, tr("重置缩放（当前 {0}）", reset.textContent))
  }
  less.onclick = () => scale(level / 1.25)
  more.onclick = () => scale(level * 1.25)
  reset.onclick = () => {
    scale(1)
    graph.scrollTop = graph.scrollLeft = 0
  }
  frame.onkeydown = event => {
    if (graph.hidden || event.ctrlKey || event.metaKey || event.altKey) return
    if (event.key === "+" || event.key === "=") more.click()
    else if (event.key === "-") less.click()
    else if (event.key === "0") reset.click()
    else return
    event.preventDefault()
  }
  const gap = (a: Touch, b: Touch) => Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY)
  let start = 0
  graph.addEventListener("touchstart", event => {
    const t = event.touches
    if (t.length === 2) start = gap(t[0], t[1]) / level
  })
  graph.addEventListener(
    "touchmove",
    event => {
      const t = event.touches
      if (t.length !== 2 || !start) return
      event.preventDefault()
      const box = graph.getBoundingClientRect()
      scale(
        gap(t[0], t[1]) / start,
        (t[0].clientX + t[1].clientX) / 2 - box.left,
        (t[0].clientY + t[1].clientY) / 2 - box.top,
      )
    },
    { passive: false },
  )
  scale(1)
  return controls
}

function pointValues(graph: HTMLElement, table: HTMLTableElement) {
  const value = el("output", "dsh-ui-readout")
  // Preserve row identities even after filtering or reordering the data view.
  const rows = [...table.tBodies[0].rows]
  const names = [...table.tHead!.rows[0].cells].map(cell => cell.textContent)
  graph.querySelectorAll("svg title").forEach(t => t.parentElement!.classList.add("dsh-ui-point"))
  graph.onclick = event => {
    const target = event.target as Element
    const mark = target.closest("[data-row]")
    if (mark) {
      const cells = [...rows[Number(mark.getAttribute("data-row"))].cells]
      value.textContent = cells.map((cell, i) => (i ? names[i] + " " : "") + cell.textContent).join(" · ")
    } else {
      value.textContent =
        target.closest(".dsh-ui-point")?.querySelector("title")?.textContent ?? target.closest("td")?.title ?? ""
    }
  }
  return value
}

export function detailChart(parts: Element[], table: HTMLTableElement, grid?: Grid) {
  const frame = el("div", "dsh-ui-chart-pane")
  const graph = el("figure", "dsh-ui-chart dsh-ui-detail-graph")
  graph.append(...parts.map(part => part.cloneNode(true)))
  graph.tabIndex = 0
  graph.setAttribute("aria-label", table.getAttribute("aria-label")!)
  graph.firstElementChild!.removeAttribute("tabindex")
  const svg = graph.querySelector("svg")
  if (svg) {
    const width = svg.getAttribute("viewBox")!.split(" ")[2]
    svg.style.minWidth = ""
    svg.style.setProperty("--detail-width", width + "px")
  }
  const readout = pointValues(graph, table)
  const tools = el("div", "dsh-ui-chart-tools")
  const control = zoom(frame, graph)
  const change = button(tr("查看数据表"))
  tools.append(control, change)
  frame.append(tools, graph, readout)
  let data: HTMLElement | undefined
  change.onclick = () => {
    if (!data) {
      data = detailTable(table, grid)
      frame.append(data)
    }
    const showData = !graph.hidden
    graph.hidden = control.hidden = readout.hidden = showData
    data.hidden = !showData
    change.textContent = showData ? tr("返回图表") : tr("查看数据表")
  }
  return frame
}
