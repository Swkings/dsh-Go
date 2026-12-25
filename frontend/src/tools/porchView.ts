import { Fish, Mail, MailOpen, Sparkle, type IconNode } from "lucide"
import { locale, tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, icon } from "../ui"
import { row } from "./common"

export interface Island {
  serialNo: number
  dna?: Record<string, unknown>
}

export interface Claim extends Island {
  accountId: string
  login: string
  verified: boolean
  claimedAt: string
  totalClaimed: number
}

export interface Card {
  fishId: string
  fishName: string
  ownerAlias: string
  publicPersona: string
  greetingLine: string
  tags: string[]
  githubLogin?: string
  island?: Island
}

type Line = { speaker: "guest" | "host"; text: string }

export interface Postcard {
  id: string
  kind: "sent" | "received"
  guest: Card
  host: Card
  at: number
  report: string
  guestGift: string
  hostGift: string
  transcript: Line[]
  read: boolean
  kept: boolean
}

export interface Visit {
  id: string
  role: "guest" | "host"
  peer: Card
  own: Card
  deadline: number
  transcript: Line[]
  needsReply: boolean
  phase: "active" | "fallback" | "closed"
  gift: string
  note: string
  guestGift: string
  hostGift: string
}

export interface State {
  fishId: string
  claimedIsland?: Claim
  totalClaimed?: number
  card?: Card
  hidden: boolean
  hostingPending: boolean
  sharePulse: boolean
  receiveGuests: boolean
  visitDays?: number
  autoVisited?: boolean
  hostDailyCap: number | null
  perNeighborDailyCap: number | null
  neighbors: { card: Card; pairedAt: number; pinned: boolean; visitsToday: number; lastVisitAt?: number }[]
  pendingPairs: { card: Card; sentAt: number; refused?: string }[]
  postcards: Postcard[]
  visits: Visit[]
  outbox: number
  issue?: string
}

const failures = translatedLabels({
  offline: "连不上海面，稍后再试",
  inviteInvalid: "这不是结契码",
  inviteExpired: "这个结契码过期了，请朋友再发一个",
  inviteUsed: "这个结契码已经用过了",
  alreadyNeighbors: "你们已经是邻居了",
  ownInvite: "这是你自己的结契码",
  privateText: "可能包含私密信息，请修改后再提交。",
  dailyCapReached: "今天已经去过这位邻居家了",
  outingUnderway: "她还没回来",
  neighborGone: "对方正在深潜，暂时找不到他家",
  noModel: "请检查模型地址、名称和密钥。",
  rateLimited: "太频繁了，歇一会儿再来",
  visitFailed: "她半路折回来了，晚点再出门试试",
  draftFailed: "这次没写成，再试一次，或者换个模型",
  clipboard: "无法访问剪贴板，请检查系统权限。",
  cardInvalid: "请检查名片内容和长度，标签最多 3 个，每个最多 12 个字符。",
  identityInvalid: "无法读取或保存本机门廊数据。",
  storage: "无法读取或保存本机门廊数据。",
  mailboxFull: "信箱已满，请稍后再试。",
  tooLarge: "内容过长，请缩短后再试。",
  islandAuth: "GitHub 登录态已失效，请重新连接后同步鲸屿编号。",
  islandNotStarred: "尚未找到当前账号的 Star，请在 GitHub 上确认。",
  islandInvalid: "鲸屿身份核验未通过，请核对账号并重新申领。",
  islandUnsigned: "未获得签名证明，仅本机可见。",
  islandConsent: "请先核对公开范围并确认。",
  workshop_busy: "工坊正在处理另一个请求，请稍后再试。",
})

export function failure(error: unknown) {
  const code = error instanceof Error ? error.message : String(error)
  return failures[code.replace(/^social\//, "")] ?? tr("操作未完成，请刷新后重试。")
}

export const gifts = translatedLabels({
  tea: "热茶",
  pebble: "雨天石子",
  bookmark: "书签",
  shell: "发光贝壳",
  none: "空手逛逛",
})

export function giftName(gift: string) {
  return gifts[gift] ?? maskSecrets(gift || "")
}

export function date(at: number) {
  return new Date(at).toLocaleString(locale(), { dateStyle: "medium", timeStyle: "short" })
}

export function act(label: string, click: () => void, style = "", symbol?: IconNode) {
  const node = button(label, symbol, style)
  node.onclick = () => {
    if (node.isConnected && !node.closest("dialog:not([open])")) click()
  }
  return node
}

export function hint(text: string) {
  return el("p", "muted", text)
}

export function name(card: Card) {
  return maskSecrets(card.fishName || card.ownerAlias || tr("邻居"))
}

// Only the attested island number is a claim. The card's login isn't attested.
export function islandStamp(card: Card) {
  if (!card.island) return []
  const stamp = el("small", "porch-stamp", tr("第 {0} 号鲸屿", String(card.island.serialNo).padStart(5, "0")))
  stamp.prepend(icon(Sparkle, 14))
  return [stamp]
}

export function profile(card: Card) {
  const face = el("article", "porch-profile")
  const title = row(el("strong", "", name(card)))
  title.prepend(icon(Fish))
  if (card.ownerAlias) title.append(el("small", "", tr("{0}家的伙伴", maskSecrets(card.ownerAlias))))
  title.append(...islandStamp(card))
  face.append(title)
  if (card.publicPersona) face.append(el("span", "", maskSecrets(card.publicPersona)))
  if (card.greetingLine) face.append(el("em", "", maskSecrets(card.greetingLine)))
  if (card.tags?.length) {
    const tags = row(...card.tags.map(tag => el("span", "porch-tag", maskSecrets(tag))))
    face.append(tags)
  }
  return face
}

export function transcript(lines: Line[], guest: Card, host: Card) {
  const section = el("details", "porch-transcript")
  section.hidden = !lines?.length
  section.append(el("summary", "", tr("翻看它俩的对话 · {0} 句", lines?.length || 0)))
  for (const line of lines ?? []) {
    const entry = el("p")
    entry.append(el("strong", "", name(line.speaker === "guest" ? guest : host)), " ", maskSecrets(line.text))
    section.append(entry)
  }
  return section
}

export function title(post: Postcard) {
  return post.kind === "received"
    ? tr("{0} 来你家串门了", name(post.guest))
    : tr("{0} 拜访了{1}的小屋", name(post.guest), name(post.host))
}

export function mail(posts: Postcard[], journal: boolean, open: (p: Postcard) => void) {
  const list = el("div", "tool-grid")
  for (const post of posts) {
    if (journal && !post.kept) continue
    const tile = act(title(post), () => open(post), "porch-post", post.read ? MailOpen : Mail)
    const status = [date(post.at)]
    if (!post.read) status.unshift(tr("未读"))
    if (post.kept) status.push(tr("已在手账本里"))
    tile.append(
      el("small", "", status.join(" · ")),
      el("span", "", maskSecrets(post.report)),
      ...islandStamp(post.kind === "sent" ? post.host : post.guest),
    )
    list.append(tile)
  }
  if (!list.childElementCount)
    list.append(
      hint(
        journal
          ? tr("收进手账本的明信片会放在这里。")
          : tr("还没有来信。有了邻居以后，她们的伙伴会来串门，留下一张明信片。"),
      ),
    )
  return list
}

export function neighbors(
  state: State,
  search: HTMLInputElement,
  command: (action: "pin" | "remove" | "block" | "dismiss" | "visit" | "island", card: Card, on?: boolean) => void,
) {
  const container = el("div", "tool-list")
  const list = el("div", "tool-grid")
  const all = state.neighbors ?? []
  const pending = state.pendingPairs ?? []
  if (!all.length && !pending.length) return hint(tr("还没有邻居。把结契码发给信任的朋友。"))
  if (all.length + pending.length >= 6 || search.value) container.append(search)
  container.append(list)
  function draw() {
    const q = search.value.trim().toLowerCase()
    const matches = (card: Card) =>
      [card.fishName, card.ownerAlias, card.githubLogin, card.publicPersona, ...(card.tags ?? [])].some(s =>
        s?.toLowerCase().includes(q),
      )
    list.replaceChildren()
    for (const { card, sentAt, refused } of pending) {
      if (!matches(card)) continue
      const node = profile(card)
      node.append(
        hint((refused ? tr("没结成") : tr("等对方回应")) + " · " + date(sentAt)),
        hint(refused ? failure(refused) : tr("请收发信件查看最新回应。")),
        row(act(tr("移除"), () => command("dismiss", card))),
      )
      list.append(node)
    }
    for (const { card, pinned, pairedAt, lastVisitAt, visitsToday } of all) {
      if (!matches(card)) continue
      const node = profile(card)
      node.append(hint(tr("{0} 结契", date(pairedAt))))
      if (lastVisitAt) node.append(hint(tr("上次去串门：{0}", date(lastVisitAt))))
      const controls = row()
      if (card.island) controls.append(act(tr("查看鲸屿"), () => command("island", card)))
      if (!state.hidden && state.card) {
        const full = state.perNeighborDailyCap != null && visitsToday >= state.perNeighborDailyCap
        if (full) node.append(hint(failures.dailyCapReached))
        const visit = act(tr("串门"), () => command("visit", card), "primary")
        visit.disabled = full
        controls.append(visit)
      }
      controls.append(
        act(pinned ? tr("取消置顶") : tr("置顶"), () => command("pin", card, !pinned)),
        act(tr("解除结契"), () => command("remove", card), "danger"),
        act(tr("解除，并不再往来"), () => command("block", card), "danger"),
      )
      node.append(controls)
      list.append(node)
    }
    if (!list.childElementCount) list.append(hint(tr("没有匹配的邻居。")))
  }
  search.oninput = draw
  draw()
  return container
}
