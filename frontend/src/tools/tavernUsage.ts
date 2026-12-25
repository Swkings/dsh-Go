import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { PathUsage } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { locale, tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { row } from "./common"
import "./tavernUsage.css"

function counts() {
  return { promptTokens: 0, cacheHitTokens: 0, completionTokens: 0, replyCount: 0 }
}

type Counts = ReturnType<typeof counts>
type Rank = { id: string; label: string; total: Counts }
const tokens = (value: Counts) => value.promptTokens + value.completionTokens

function add(total: Counts, usage: Counts) {
  total.promptTokens += usage.promptTokens
  total.cacheHitTokens += usage.cacheHitTokens
  total.completionTokens += usage.completionTokens
  total.replyCount += usage.replyCount
}

function figures(value: Counts) {
  const list = el("dl")
  const format = new Intl.NumberFormat(locale()).format
  function metric(key: string, label: string, text: string) {
    const group = el("div")
    const count = el("dd", "", text)
    count.dataset.metric = key
    group.append(el("dt", "", label), count)
    list.append(group)
  }
  const { promptTokens, completionTokens, cacheHitTokens, replyCount } = value
  metric("tokens", tr("总 Token 数"), format(tokens(value)))
  metric("prompt", tr("累计输入"), format(promptTokens))
  metric("completion", tr("累计输出"), format(completionTokens))
  metric("replies", tr("回复数"), format(replyCount))
  metric("cache", tr("读取缓存"), format(cacheHitTokens))
  metric("rate", tr("缓存命中率"), promptTokens ? Math.round((100 * cacheHitTokens) / promptTokens) + "%" : "—")
  return list
}

function breakdown(style: string, label: string, total: Counts) {
  const details = el("details", style)
  const summary = el("summary")
  summary.append(label, el("strong", "", tokens(total).toLocaleString(locale()) + " Token"))
  details.append(summary)
  details.ontoggle = () => {
    if (details.open && details.childElementCount === 1) details.append(figures(total))
  }
  return details
}

export function showUsage(dialog: HTMLDialogElement, cardID: string, id: string) {
  const current = button(tr("本对话"), undefined, "tavern-usage-current")
  const all = button(tr("全部对话"), undefined, "tavern-usage-all")
  const status = el("small", "muted")
  status.setAttribute("role", "status")
  const body = el("div", "tavern-usage-body")
  dialog.classList.add("tavern-usage")
  dialog.append(
    row(current, all),
    el("p", "", tr("仅统计各对话当前分支中模型上报的回复用量，含隐藏回复。未上报的不估算。缓存命中已计入输入。")),
    status,
    body,
  )

  let generation = 0
  let pending: ReturnType<typeof service.TavernPathUsage> | ReturnType<typeof service.TavernShelf> | undefined
  async function load(wholeShelf: boolean) {
    const run = ++generation
    const active = () => dialog.open && run === generation
    void pending?.cancel?.()
    current.disabled = !wholeShelf
    all.disabled = wholeShelf
    current.setAttribute("aria-pressed", String(!wholeShelf))
    all.setAttribute("aria-pressed", String(wholeShelf))
    body.replaceChildren()
    status.textContent = tr("正在读取用量…")
    const models = new Map<string, Counts>()
    const total = counts()
    const ranks: Rank[] = []
    function collect(buckets: PathUsage[] | null) {
      const chat = counts()
      for (const bucket of buckets ?? []) {
        const model = models.get(bucket.model) ?? counts()
        add(model, bucket)
        models.set(bucket.model, model)
        add(chat, bucket)
      }
      add(total, chat)
      return chat
    }
    try {
      if (wholeShelf) {
        const shelf = await (pending = service.TavernShelf())
        if (!active()) return
        const chats = (shelf ?? []).flatMap(({ card, chats }) => (chats ?? []).map(chat => ({ card, chat })))
        for (const [index, { card, chat }] of chats.entries()) {
          status.textContent = tr("正在统计对话 {0} / {1}", index + 1, chats.length)
          const buckets = await (pending = service.TavernPathUsage(card.id, chat.id))
          if (!active()) return
          const subtotal = collect(buckets)
          if (!subtotal.replyCount) continue
          const name = chat.groupTitle ? tr("群聊 · {0}", chat.groupTitle) : card.name
          const label = [
            maskSecrets(name),
            new Date(chat.updatedAt).toLocaleString(locale()),
            chat.id.slice(0, 6),
          ].join(" · ")
          ranks.push({ id: chat.id, label, total: subtotal })
        }
      } else {
        const buckets = await (pending = service.TavernPathUsage(cardID, id))
        if (!active()) return
        collect(buckets)
      }
    } catch {
      if (!active()) return
      const retry = button(tr("重试"))
      retry.onclick = () => load(wholeShelf)
      status.textContent = ""
      body.append(el("p", "problem", tr("无法读取会话用量。")), retry)
      return
    } finally {
      if (active()) pending = undefined
    }
    status.textContent = ""
    if (!total.replyCount) {
      body.append(el("p", "tavern-usage-empty", tr("暂无模型上报的用量。")))
      return
    }
    const stats = figures(total)
    stats.classList.add("tavern-usage-total")
    body.append(stats, el("h3", "", tr("按模型统计")))
    for (const [name, value] of [...models].sort((a, b) => tokens(b[1]) - tokens(a[1]))) {
      body.append(breakdown("tavern-usage-model", maskSecrets(name) || tr("未指定模型"), value))
    }
    if (wholeShelf) {
      body.append(el("h3", "", tr("对话用量排行")))
      ranks.sort((a, b) => tokens(b.total) - tokens(a.total))
      for (const [i, rank] of ranks.entries()) {
        const item = breakdown("tavern-usage-rank", i + 1 + ". " + rank.label, rank.total)
        item.dataset.chat = rank.id
        body.append(item)
      }
    }
  }
  current.onclick = () => load(false)
  all.onclick = () => load(true)
  dialog.addEventListener("close", () => void pending?.cancel?.())
  dialog.showModal()
  void load(false)
}
