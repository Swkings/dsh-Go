import { copyGrid, type Grid } from "./dshUICsv"
import { locale, tr } from "./i18n"
import { button, el } from "./ui"

function numeric(value: string) {
  const normalized = value.replace(/^−/, "-")
  if (!/^[+-]?(?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d+)?(?:[eE][+-]?\d+)?%?$/.test(normalized)) return NaN
  return Number(normalized.replace(/[,%]/g, "")) / (normalized.endsWith("%") ? 100 : 1)
}

const blank = (value: string) => !value || value === "—"

export function detailTable(table: HTMLTableElement, grid?: Grid) {
  const pane = el("div", "dsh-ui-data-pane")
  const tools = el("div", "dsh-ui-filter")
  const filter = el("input")
  filter.type = "search"
  filter.placeholder = tr("搜索表格")
  filter.setAttribute("aria-label", filter.placeholder)
  const count = el("output")
  tools.append(filter, count)
  const scroll = el("div", "dsh-ui-grid")
  scroll.tabIndex = 0
  table.removeAttribute("tabindex")
  scroll.append(table)
  const foot = el("div", "dsh-ui-data-foot")
  pane.append(tools, scroll, foot)
  const body = table.tBodies[0]
  const rows = [...body.rows].map((row, index) => ({
    row,
    index,
    values: [...row.cells].map(c => c.textContent!.trim()),
  }))
  const headers = [...table.tHead!.rows[0].cells]
  const collator = new Intl.Collator(locale(), { numeric: true, sensitivity: "base" })
  let column = -1
  let order = 0
  const labels = headers.map((header, i) => header.textContent || tr("第 {0} 列", i + 1))
  const sorters = headers.map((header, i) => {
    const sort = button("")
    sort.setAttribute("aria-label", tr("按 {0} 排序", labels[i]))
    sort.title = labels[i]
    sort.onkeydown = event => {
      const positions: Record<string, number> = {
        ArrowLeft: i - 1,
        ArrowRight: i + 1,
        Home: 0,
        End: headers.length - 1,
      }
      const next = positions[event.key]
      if (!sorters[next]) return
      event.preventDefault()
      sorters[next].focus({ preventScroll: true })
      // WebKit may leave a partially visible heading behind the frozen first column.
      const box = headers[next].getBoundingClientRect()
      const start = headers[0].getBoundingClientRect().right
      if (!next) scroll.scrollLeft = 0
      else if (box.left < start || box.right > scroll.getBoundingClientRect().right)
        scroll.scrollLeft += box.left - start
    }
    sort.onclick = () => {
      order = column !== i || !order ? 1 : order === 1 ? -1 : 0
      column = i
      render()
    }
    header.replaceChildren(sort)
    return sort
  })

  function render() {
    headers.forEach((header, i) => {
      const direction = i === column ? order : 0
      header.setAttribute("aria-sort", direction > 0 ? "ascending" : direction < 0 ? "descending" : "none")
      sorters[i].textContent = (direction > 0 ? "↑ " : direction < 0 ? "↓ " : "↕ ") + labels[i]
    })
    const term = filter.value.trim().toLocaleLowerCase(locale())
    const shown = rows.filter(r => r.values.some(v => v.toLocaleLowerCase(locale()).includes(term)))
    if (order) {
      const byNumber = rows.every(row => blank(row.values[column]) || Number.isFinite(numeric(row.values[column])))
      shown.sort((a, b) => {
        const x = a.values[column],
          y = b.values[column]
        if (blank(x) || blank(y)) return Number(blank(x)) - Number(blank(y))
        return order * (byNumber ? numeric(x) - numeric(y) : collator.compare(x, y))
      })
    }
    body.replaceChildren(...shown.map(r => r.row))
    scroll.scrollTop = 0
    count.textContent = shown.length ? shown.length + " / " + rows.length : tr("没有匹配的行")
    foot.replaceChildren()
    if (grid && shown.length) {
      // The chart may display derived totals. CSV retains only its original series.
      const status = el("output")
      const copy = copyGrid(
        [grid[0], ...shown.map(r => grid[r.index + 1])],
        message => (status.textContent = message),
      )
      foot.append(copy, status)
    }
  }
  filter.oninput = render
  render()
  return pane
}
