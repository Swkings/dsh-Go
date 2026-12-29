import { Copy } from "lucide"
import { tr } from "./i18n"
import { button, el, notify } from "./ui"
import type { Series } from "./dshUIChartCore"

type Cell = string | number | null
export type Grid = Cell[][]

// The source of a text cell can be the model. Preserve a numeric sign
// without turning a formula-like label into a spreadsheet instruction.
const signed = /^[+-](?:(?:\d{1,3}(?:,\d{3})+|\d+)(?:\.\d+)?|\.\d+)(?:[eE][+-]?\d+)?%?$/
function field(value: Cell) {
  if (typeof value !== "string") return String(value ?? "")
  if (/^[=+\-@\t\r]/.test(value) && !signed.test(value)) value = "'" + value
  return /[",\r\n]/.test(value) ? '"' + value.replaceAll('"', '""') + '"' : value
}

export function seriesGrid(labels: string[], series: Series[]): Grid {
  return [
    ["", ...series.map(s => s.name)],
    ...labels.map((label, i) => [label, ...series.map(s => s.values[i])]),
  ]
}

export function copyGrid(grid: Grid, report = notify) {
  const actions = el("div", "dsh-ui-csv")
  const copy = button(tr("复制 CSV"), Copy)
  actions.append(copy)
  copy.onclick = async () => {
    const csv = grid.map(row => row.map(field).join(",")).join("\n")
    try {
      await navigator.clipboard.writeText(csv)
      actions.replaceChildren(copy)
      if (copy.isConnected) report(tr("已复制"))
    } catch {
      if (!copy.isConnected) return
      const manual = el("textarea")
      manual.readOnly = true
      manual.value = csv
      manual.setAttribute("aria-label", copy.textContent!)
      actions.replaceChildren(copy, manual)
      manual.focus()
      manual.select()
      report(tr("无法访问剪贴板，请选中文本手动复制"))
    }
  }
  return actions
}
