import { ChevronRight } from "lucide"
import type { TurnBoundary, TurnMark } from "../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import { tr, locale } from "./i18n"
import { turnTraces, type TurnTrace, type Span } from "./turnTrace"
import { formatTokens } from "./usage"
import { button, el, icon, modal } from "./ui"
import "./turnFootnotes.css"

function duration(ms: number) {
  if (ms < 0) return tr("0 秒")
  if (ms < 100) return tr("<0.1 秒")
  if (ms < 10000) return tr("{0} 秒", Number((ms / 1000).toFixed(1)).toLocaleString(locale()))
  const s = Math.round(ms / 1000)
  const two = (n: number) => String(n % 60).padStart(2, "0")
  if (s < 60) return tr("{0} 秒", s)
  const minutes = Math.floor(s / 60)
  return minutes < 60
    ? tr("{0} 分 {1} 秒", minutes, two(s))
    : tr("{0} 小时 {1} 分", Math.floor(minutes / 60), two(minutes))
}

function outcome(edge: TurnBoundary) {
  switch (edge.reason) {
    case "completed":
      return tr("已完成")
    case "max-tokens":
      return tr("输出达到上限")
    case "error":
      return tr("失败")
    case "blocked":
      return tr("已被拦截")
    case "interrupted":
      return tr("已中断")
    case "aborted":
      return tr("已停止")
    default:
      return ""
  }
}

function label(trace: TurnTrace, hideTokens = false) {
  const items = [duration(trace.duration)]
  if (trace.steps) items.push(tr("{0} 步", trace.steps))
  if (hideTokens) return items.join(" · ")
  if (trace.total != null) items.push(formatTokens(trace.total) + " tokens")
  if (trace.speed != null)
    items.push(tr("{0} tokens/秒", trace.speed < 9.95 ? trace.speed.toFixed(1) : Math.round(trace.speed)))
  return items.join(" · ")
}

function breakdown(trace: TurnTrace) {
  const data = el("dl", "turn-breakdown")
  data.setAttribute("aria-label", tr("用量"))
  const row = (name: string, value: string | number) =>
    data.append(el("dt", "", name), el("dd", "", value.toLocaleString(locale())))
  row(tr("用时"), duration(trace.duration))
  if (trace.model) row(tr("模型耗时"), duration(trace.model))
  if (trace.tools) row(tr("工具耗时"), duration(trace.tools))
  if (trace.waiting) row(tr("等待耗时"), duration(trace.waiting))
  const u = trace.usage
  if (u) {
    row(tr("未缓存输入"), u.input)
    row(tr("读取缓存"), u.read)
    row(tr("写入缓存"), u.write)
    row(tr("输出用量"), u.output)
    if (u.reasoning)
      data.lastElementChild!.append(el("small", "muted", tr("其中推理 {0}", u.reasoning.toLocaleString(locale()))))
  }
  return data
}

function stepRow(span: Span) {
  const titles = { model: tr("模型"), tool: tr("调用工具"), approval: tr("等待确认"), question: tr("等待回答") }
  const row = el("li")
  const info = el("div")
  info.append(el("strong", "", titles[span.kind]))
  const details: string[] = []
  if (span.failed) details.push(tr("失败"))
  if (span.interrupted) details.push(tr("已中断"))
  if (span.retries) details.push(tr("重试次数") + " " + span.retries)
  if (span.first && span.first >= span.start && span.first <= span.start + span.duration) {
    details.push(tr("首字") + " " + duration(span.first - span.start))
    details.push(tr("生成") + " " + duration(span.start + span.duration - span.first))
  }
  if (span.usage) details.push(tr("输出用量") + " " + span.usage.output.toLocaleString(locale()))
  if (details.length) info.append(el("small", "muted", details.join(" · ")))
  row.append(info, el("span", "", duration(span.duration)))
  return row
}

function show(trace: TurnTrace, edge: TurnBoundary) {
  const view = modal(tr("本轮轨迹"))
  view.classList.add("turn-trace")
  const summary = [outcome(edge), label(trace)].filter(Boolean).join(" · ")
  view.append(el("p", "", summary), breakdown(trace))
  if (trace.model + trace.tools + trace.waiting > trace.duration)
    view.append(el("p", "muted", tr("并行步骤的耗时分别计算，合计可能超过本轮用时。")))
  if (trace.spans.length) {
    const list = el("ol", "turn-steps")
    list.append(...trace.spans.map(stepRow))
    view.append(list)
  } else view.append(el("p", "muted", tr("本轮没有可计时的步骤")))
  view.showModal()
  return view
}

export class TurnFootnotes {
  marks: TurnMark[] = []
  hidden = { turnFooter: false, tokenCount: false }
  private dialog?: HTMLDialogElement
  constructor(private root: HTMLElement) {}
  close() {
    this.dialog?.close()
    this.dialog = undefined
  }

  paint(edges: TurnBoundary[]) {
    for (const old of this.root.querySelectorAll(":scope > .turn-footnote")) old.remove()
    if (this.hidden.turnFooter) {
      this.close()
      return
    }
    if (!edges.length) return
    const rows = this.root.querySelectorAll<HTMLElement>(":scope > .message[data-seq]")
    let cursor = 0
    for (const { first, edge, trace } of turnTraces(edges, this.marks)) {
      while (cursor < rows.length && Number(rows[cursor].dataset.seq) < edge.seq) cursor++
      const last = rows[cursor - 1]
      if (!last || Number(last.dataset.seq) < first.seq) continue
      const text = label(trace, this.hidden.tokenCount)
      const note = button("", undefined, "turn-footnote")
      note.append(el("span", "", text), icon(ChevronRight, 15))
      note.setAttribute("aria-label", [tr("本轮轨迹"), outcome(edge), text].filter(Boolean).join(" · "))
      note.setAttribute("aria-haspopup", "dialog")
      note.onclick = () => {
        if (this.root.inert || !this.root.contains(note)) return
        const dialog = (this.dialog = show(trace, edge))
        dialog.addEventListener(
          "close",
          () => {
            if (this.dialog === dialog) this.dialog = undefined
          },
          { once: true },
        )
      }
      last.after(note)
    }
  }
}
