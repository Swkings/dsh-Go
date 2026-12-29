import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { RollEntry, RollPanel } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { maskSecrets, withoutAppNotes } from "../privacy"
import { button, el } from "../ui"
import { row } from "./common"
import { tavernError } from "./tavernError"
import "./tavernRolls.css"

function receipt(item: RollEntry) {
  const card = el("article", "tool-card tavern-rolls-item")
  card.append(el("small", "muted", tr("来源消息 · 节点 {0}", item.source)))
  if (item.status !== "committed") {
    const invalid = item.code === "invalid_argument" || item.code === "invalid_arguments"
    card.append(el("strong", "", invalid ? tr("参数无效，未掷骰") : tr("未掷骰")))
    return card
  }
  const label = maskSecrets(withoutAppNotes(item.label)).trim()
  if (label) card.append(el("div", "tavern-rolls-label", label))
  // The ledger owns both the total and verdict, even when a target is zero.
  const line = row(el("strong", "", tr("{0} 掷出 {1}", maskSecrets(item.dice), item.total)))
  if (item.target != null && item.pass != null) {
    const verdict = item.pass ? tr("目标 {0}，成功", item.target) : tr("目标 {0}，未通过", item.target)
    line.append(el("span", "tavern-rolls-verdict", verdict))
  }
  card.append(line)
  const { values, modifier } = item
  if (values?.length && (values.length > 1 || modifier !== 0)) {
    const adjustment = modifier < 0 ? " − " + -modifier : modifier > 0 ? " + " + modifier : ""
    card.append(el("span", "muted tavern-rolls-working", values.join(" + ") + adjustment))
  }
  return card
}

export function showRolls(dialog: HTMLDialogElement, cardID: string, id: string) {
  const body = el("div", "tool-list")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  const refresh = button(tr("刷新"), undefined, "tavern-rolls-refresh")

  async function load(previous?: RollPanel) {
    if (!dialog.open || refresh.disabled) return
    refresh.disabled = true
    body.replaceChildren()
    problem.textContent = ""
    status.textContent = tr("正在读取…")
    let refused = ""
    let focus: HTMLElement = refresh
    if (previous) {
      try {
        await service.TavernSetRolls(cardID, id, !previous.enabled, previous.revision)
      } catch (error) {
        // A lost response may follow a successful write. Never replay it on refresh.
        if ((error instanceof Error ? error.message : String(error)).startsWith("tavern/"))
          refused = tavernError(error, "codes-only")
      }
      if (!dialog.open) return
    }
    try {
      const next = await service.TavernRolls(cardID, id)
      if (!dialog.open) return
      if (
        refused ||
        !next.revision ||
        (previous && (next.revision === previous.revision || next.enabled === previous.enabled))
      ) {
        problem.textContent = refused || tr("暂时无法核对更改，请刷新后确认。")
        return
      }
      const toggle = display(next)
      if (!toggle.disabled) focus = toggle
    } catch (error) {
      if (dialog.open)
        problem.textContent =
          refused || (previous ? tr("暂时无法核对更改，请刷新后确认。") : tavernError(error, "codes-only"))
    } finally {
      status.textContent = ""
      refresh.disabled = false
      if (dialog.open && (previous || problem.textContent)) focus.focus()
    }
  }

  function display(panel: RollPanel) {
    const toggle = el("input", "tavern-rolls-toggle")
    toggle.type = "checkbox"
    toggle.checked = panel.enabled
    toggle.disabled = panel.protected && !panel.enabled
    const label = el("label", "tool-row")
    label.append(toggle, tr("允许模型在本对话中掷骰"))
    body.append(
      label,
      el("p", "muted", tr("仅在 DeepSeek 关闭思考、未使用前缀续写且主持卡和发言卡均允许时，模型才能主动掷骰。")),
      el("p", "muted", tr("关闭会撤销所有分支的授权，并停止读取回执。已有回执会保留。")),
    )
    toggle.onchange = () => {
      toggle.checked = panel.enabled
      if (!dialog.open || toggle.disabled || !body.contains(toggle)) return
      if (panel.enabled) return void load(panel)
      toggle.disabled = true
      const review = el("section", "tool-card tavern-rolls-review")
      const back = button(tr("取消"))
      const enable = button(tr("确认授权掷骰"), undefined, "primary tavern-rolls-confirm")
      back.onclick = () => {
        review.remove()
        toggle.disabled = false
        toggle.focus()
      }
      enable.onclick = () => {
        if (body.contains(enable)) void load(panel)
      }
      review.append(
        el(
          "div",
          "",
          tr("授权适用于本对话的所有分支。掷骰结果会返回模型。每次回复最多追加 3 次模型请求，可能产生额外费用。"),
        ),
        row(back, enable),
      )
      body.append(review)
      back.focus()
    }
    if (panel.protected) {
      body.append(el("p", "muted", tr("当前分支受保护，无法开启掷骰或查看回执。")))
    } else if (panel.receiptsUnavailable) {
      body.append(el("p", "problem", tr("无法读取掷骰回执。仍可关闭授权。")))
    } else if (panel.enabled) {
      const receipts = panel.receipts ?? []
      body.append(el("h3", "", tr("当前分支的掷骰回执 · {0}", receipts.length)))
      if (!receipts.length) body.append(el("p", "muted", tr("当前分支暂无掷骰回执。")))
      for (const item of receipts) body.append(receipt(item))
    }
    return toggle
  }

  refresh.onclick = () => void load()
  dialog.classList.add("tavern-rolls")
  dialog.append(status, problem, body, row(refresh))
  dialog.addEventListener("close", () => body.replaceChildren())
  dialog.showModal()
  void load()
}
