import { ChartColumn } from "lucide"
import type { SessionUsage } from "./api"
import { locale, tr } from "./i18n"
import { button, el, icon, modal, setIconTitle } from "./ui"
import "./usage.css"

// Model window sizes use decimal K/M units in every locale.
export function formatTokens(n: number) {
  if (n < 1000) return String(n)
  const k = Number((n / 1000).toFixed(n < 100000 ? 1 : 0))
  return k < 1000 ? k + "K" : Number((n / 1000000).toFixed(2)) + "M"
}

function percent(fraction: number) {
  return fraction > 0 && fraction < 0.01 ? "<1%" : Math.round(fraction * 100) + "%"
}

function context(u: SessionUsage) {
  const used = u.projectedTokens ?? u.pressureTokens
  const size = u.contextWindow
  if (used == null || size == null || size <= 0) return
  const fraction = Math.max(0, Math.min(1, used / size))
  const text = (u.projectedTokens != null ? "≈" : "") + percent(fraction)
  const label = u.projectedTokens != null ? tr("预计下次请求") : tr("上次请求实测")
  const tone = fraction > 0.85 ? "high" : fraction >= 0.6 ? "medium" : "low"
  return { used, size, fraction, text, label, tone }
}

function details(usage: SessionUsage) {
  const result = document.createDocumentFragment()
  const format = new Intl.NumberFormat(locale()).format
  function row(list: HTMLElement, label: string, value?: string | number) {
    if (value == null) return
    list.append(el("dt", "", label), el("dd", "", typeof value === "number" ? format(value) : value))
  }

  const projection = context(usage)
  const limits = el("dl")
  row(limits, tr("预计下次请求"), usage.projectedTokens)
  row(limits, tr("上次请求实测"), usage.pressureTokens)
  row(limits, tr("上下文窗口"), usage.contextWindow)
  const breakdown = el("dl", "usage-breakdown")
  row(breakdown, tr("系统"), usage.systemTokens)
  row(breakdown, tr("工具"), usage.toolsTokens)
  row(breakdown, tr("消息"), usage.messageTokens)
  if (limits.childElementCount || breakdown.childElementCount) {
    const section = el("section")
    section.append(el("h3", "", tr("上下文") + " · Token"))
    if (projection) {
      const { used, size, text, label, fraction, tone } = projection
      const summary = el("div", "usage-summary")
      summary.dataset.tone = tone
      const meter = el("progress")
      meter.value = fraction
      meter.setAttribute("aria-label", label)
      meter.setAttribute("aria-valuetext", text)
      const value = el("span")
      value.append(el("strong", "", text), " " + label)
      summary.append(value, el("span", "", formatTokens(used) + " / " + formatTokens(size)), meter)
      if (tone === "high") summary.append(el("small", "", tr("上下文占用较高")))
      section.append(summary)
    }
    if (limits.childElementCount) section.append(limits)
    if (breakdown.childElementCount) {
      section.append(breakdown, el("small", "", tr("分项单独估算，合计可能略有出入")))
    }
    result.append(section)
  }

  const totals = el("dl")
  const { uncachedInput, cacheRead, cacheWrite, output, turns, llmMs, toolMs } = usage
  if (uncachedInput != null || cacheRead != null || cacheWrite != null) {
    const input = (uncachedInput ?? 0) + (cacheRead ?? 0) + (cacheWrite ?? 0)
    row(totals, tr("累计输入"), input)
    row(totals, tr("未缓存输入"), uncachedInput)
    row(totals, tr("读取缓存"), cacheRead)
    row(totals, tr("写入缓存"), cacheWrite)
    if (input > 0) row(totals, tr("缓存命中率"), percent((cacheRead ?? 0) / input))
  }
  row(totals, tr("累计输出"), output)
  const timing = el("dl")
  row(timing, tr("对话轮数"), turns)
  if (llmMs != null) row(timing, tr("模型耗时"), format(llmMs) + " ms")
  if (toolMs != null) row(timing, tr("工具耗时"), format(toolMs) + " ms")
  if (totals.childElementCount || timing.childElementCount) {
    const section = el("section")
    section.append(el("h3", "", tr("本对话") + (totals.childElementCount ? " · Token" : "")))
    if (totals.childElementCount) section.append(totals)
    if (timing.childElementCount) section.append(timing)
    result.append(section)
  }
  return result
}

export class Usage {
  readonly root = button("", undefined, "usage-trigger")
  private current?: SessionUsage
  private dialog?: HTMLDialogElement

  constructor() {
    this.root.hidden = true
    this.root.setAttribute("aria-haspopup", "dialog")
    this.root.onclick = () => {
      if (!this.current || this.dialog?.open) return
      const view = modal(tr("会话用量"))
      this.dialog = view
      view.classList.add("usage-dialog")
      const body = el("div", "usage-details")
      body.append(details(this.current))
      view.append(body)
      view.addEventListener("close", () => {
        if (this.dialog === view) this.dialog = undefined
      })
      view.showModal()
    }
  }

  update(usage?: SessionUsage) {
    this.current = usage && Object.values(usage).some(value => value != null) ? usage : undefined
    this.root.hidden = !this.current
    this.root.replaceChildren()
    if (!this.current) {
      this.root.removeAttribute("title")
      this.root.removeAttribute("aria-label")
      this.dialog?.close()
      this.dialog = undefined
      return
    }
    const projection = context(this.current)
    if (projection) {
      const { text, label, fraction, tone } = projection
      const ring = el("span", "usage-ring")
      ring.dataset.tone = tone
      ring.style.setProperty("--fraction", fraction * 100 + "%")
      this.root.append(ring, text)
      setIconTitle(this.root, [tr("查看会话用量"), tr("上下文"), label + " " + text].join(" · "))
    } else {
      this.root.append(icon(ChartColumn))
      setIconTitle(this.root, tr("查看会话用量"))
    }
    if (this.dialog?.open) this.dialog.querySelector(".usage-details")!.replaceChildren(details(this.current))
  }

  relabel() {
    this.dialog?.close()
    this.update(this.current)
  }
}
