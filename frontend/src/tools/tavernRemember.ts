import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type {
  RememberPanel,
  RememberProposal,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { row } from "./common"
import { tavernError } from "./tavernError"
import "./tavernRemember.css"

type Change = { write: () => Promise<void>; applied: (next: RememberPanel) => boolean }

export function showRemember(
  dialog: HTMLDialogElement,
  cardID: string,
  id: string,
  pending: (count?: number) => void,
) {
  const body = el("div", "tool-list")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  const refresh = button(tr("刷新"), undefined, "tavern-remember-refresh")
  let busy = false

  // A lost response can follow a successful commit. Only re-read, never replay a decision.
  async function load(change?: Change) {
    if (!dialog.open || busy) return
    busy = refresh.disabled = true
    body.replaceChildren()
    problem.textContent = ""
    status.textContent = tr("正在读取…")
    let failed = ""
    let refused = false
    if (change) {
      try {
        await change.write()
      } catch (e) {
        failed = tavernError(e, "codes-only")
        refused = (e instanceof Error ? e.message : String(e)).startsWith("tavern/")
      }
      // Closing the manager also ends permission to fetch proposal text.
      if (!dialog.open) {
        pending()
        return
      }
    }
    try {
      const next = await service.TavernRemember(cardID, id)
      if (!dialog.open) {
        if (change) pending()
        return
      }
      if (!next.revision) throw new Error()
      pending(next.proposals?.length ?? 0)
      if (change && (refused || !change.applied(next))) {
        problem.textContent = failed || tr("暂时无法核对更改，请刷新后确认。")
        return
      }
      display(next)
    } catch (e) {
      if (change) pending()
      if (dialog.open)
        problem.textContent =
          failed || (change ? tr("暂时无法核对更改，请刷新后确认。") : tavernError(e, "codes-only"))
    } finally {
      status.textContent = ""
      busy = refresh.disabled = false
      if (dialog.open && problem.textContent) refresh.focus()
    }
  }

  function display(panel: RememberPanel) {
    const { revision, enabled } = panel
    const toggle = el("input", "tavern-remember-toggle")
    toggle.type = "checkbox"
    toggle.checked = enabled
    const label = el("label", "tool-row")
    label.append(toggle, tr("为本对话收集记忆提案"))
    const setting = el("section", "tool-list")
    setting.append(
      label,
      el("p", "muted", tr("仅在 DeepSeek 关闭思考、未使用前缀续写且主持卡和发言卡均允许时，模型才能提出记忆。")),
    )
    body.append(
      setting,
      el(
        "p",
        "muted",
        tr("读取权限在「导演」中单独设置。开启导演记忆后，主模型可能收到命中的记忆正文，世界书宏也可能修改变量。"),
      ),
      el("p", "muted", tr("仅显示当前分支的提案和在此确认的记忆。修改或删除来源消息后，对应条目失效。")),
    )

    function run(origin: HTMLElement, change: Change) {
      if (!body.contains(origin)) return
      void load({ write: change.write, applied: next => next.revision !== revision && change.applied(next) })
    }
    function confirm(
      origin: HTMLButtonElement | HTMLInputElement,
      section: HTMLElement,
      question: string,
      agree: string,
      change: Change,
    ) {
      if (!dialog.open || busy || origin.disabled || !body.contains(origin)) return
      const controls = body.querySelectorAll<HTMLInputElement | HTMLButtonElement>("button:enabled, input:enabled")
      controls.forEach(control => (control.disabled = true))
      const review = el("div", "tool-list tavern-remember-review")
      const back = button(tr("取消"))
      const yes = button(
        agree,
        undefined,
        (origin === toggle && !enabled ? "primary" : "danger") + " tavern-remember-confirm",
      )
      back.onclick = () => {
        review.remove()
        controls.forEach(control => (control.disabled = false))
        origin.focus()
      }
      yes.onclick = () => run(yes, change)
      review.append(el("p", "", question), row(back, yes))
      section.append(review)
      back.focus()
    }
    toggle.onchange = () => {
      toggle.checked = enabled
      confirm(
        toggle,
        setting,
        enabled
          ? tr("关闭后将丢弃本对话所有分支的待确认提案。已记住的内容会保留。")
          : tr("为本对话的所有分支收集提案。回复完成后，提案保存在本机，逐条确认后才加入记忆。"),
        enabled ? tr("关闭并丢弃") : tr("确认开启收集"),
        {
          write: () => service.TavernSetRemember(cardID, id, !enabled, revision),
          applied: next => next.enabled === !enabled && (!enabled || !next.proposals?.length),
        },
      )
    }

    function entry(item: RememberProposal, accepted: boolean) {
      const card = el("article", "tavern-remember-item")
      const text = maskSecrets(item.text)
      const keywords = el("ul")
      keywords.setAttribute("aria-label", tr("关键词"))
      let masked = text !== item.text
      for (const keyword of item.keywords ?? []) {
        const safe = maskSecrets(keyword)
        if (safe !== keyword) masked = true
        keywords.append(el("li", "", safe))
      }
      card.append(
        el("small", "muted", tr("来源消息 · 节点 {0}", item.source)),
        el("div", "tavern-remember-text", text),
        keywords,
      )
      function decision(action: "accept" | "reject" | "forget"): Change {
        return {
          write: () => service.TavernDecideRemember(cardID, id, item.id, action, revision),
          applied: next => {
            if (next.proposals?.some(p => p.id === item.id)) return false
            const fact = next.facts?.find(f => f.id === item.id)
            if (action !== "accept") return !fact
            return (
              fact?.source === item.source &&
              fact.text === item.text &&
              JSON.stringify(fact.keywords) === JSON.stringify(item.keywords)
            )
          },
        }
      }
      if (accepted) {
        const forget = button(tr("忘记"), undefined, "danger tavern-remember-forget")
        forget.onclick = () => confirm(forget, card, tr("删除这条记忆？"), tr("确认删除"), decision("forget"))
        card.append(row(forget))
      } else {
        const reject = button(tr("拒绝"), undefined, "tavern-remember-reject")
        reject.onclick = () => run(reject, decision("reject"))
        const accept = button(tr("确认记住"), undefined, "primary tavern-remember-accept")
        if (masked) {
          card.append(el("p", "problem", tr("疑似敏感内容已遮挡，无法确认此提案。")))
          accept.disabled = true
        } else accept.onclick = () => run(accept, decision("accept"))
        card.append(row(reject, accept))
      }
      body.append(card)
    }
    body.append(el("h3", "", tr("待确认 · {0}", panel.proposals?.length ?? 0)))
    for (const p of panel.proposals ?? []) entry(p, false)
    body.append(el("h3", "", tr("已记住 · {0}", panel.facts?.length ?? 0)))
    for (const p of panel.facts ?? []) entry(p, true)
  }

  refresh.onclick = () => void load()
  dialog.classList.add("tavern-remember")
  dialog.append(status, problem, body, row(refresh))
  dialog.addEventListener("close", () => body.replaceChildren())
  dialog.showModal()
  void load()
}
