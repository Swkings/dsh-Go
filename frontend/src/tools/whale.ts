import { ExternalLink, Sparkles } from "lucide"
import { OpenCommunityLink } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { el } from "../ui"
import { row } from "./common"
import type { Run, Sheet } from "./porchForms"
import { act, date, hint, type Claim, type State, type Island } from "./porchView"
import { whaleAccount, type Account } from "./whaleAccount"
import "./whale.css"

const covers = import.meta.glob<string>("../../../app/assets/whale_island/covers/*.webp", {
  eager: true,
  query: "?url",
  import: "default",
})
const islandName = (serial: number) => tr("第 {0} 号鲸屿", String(serial).padStart(5, "0"))
const publicFields = () => tr("名片将公开 GitHub 数字 ID 和用户名、门廊 ID、鲸屿编号、外观数据、哈希和签名证明。")
const authorize = () => tr("GitHub 登录凭据和本机门廊 ID 将发送至 go.chimneys.ai，供服务核验公开身份和 Star。")
const withdraw = () => tr("名片将移除 GitHub 和鲸屿信息。申领记录保留，已发送的副本无法收回。")

function identity(claim: Claim) {
  return islandName(claim.serialNo) + " · @" + maskSecrets(claim.login)
}

function banner(state: State) {
  const section = el("div", "whale-banner")
  const claim = state.claimedIsland
  const photo = el("img")
  photo.alt = ""
  photo.src =
    covers["../../../app/assets/whale_island/covers/" + (claim?.dna?.theme ?? "midnight_galaxy") + ".webp"]
  const detail = el("div")
  detail.append(el("strong", "", claim ? identity(claim) : tr("鲸屿")))
  if (claim) detail.append(hint(tr("已申领 · {0}", date(Date.parse(claim.claimedAt)))))
  detail.append(
    el(
      "small",
      "",
      claim
        ? claim.verified
          ? tr("已通过签名核验")
          : tr("未获得签名证明，仅本机可见。")
        : tr("点 Star 领取专属编号"),
    ),
  )
  section.append(photo, detail)
  return section
}

export function whalePanel(state: State, open: () => Sheet, run: Run, viewIsland: (island?: Island) => void) {
  const panel = banner(state)
  panel.append(
    row(
      act(state.claimedIsland ? tr("我的鲸屿") : tr("申领鲸屿"), () => manage(open(), state, run), "", Sparkles),
      act(state.claimedIsland ? tr("打开 3D 小屋") : tr("先逛 3D 小屋"), () => viewIsland(state.claimedIsland)),
    ),
  )
  return panel
}

export function cardIdentity(state: State) {
  const card = state.card
  if (!card?.githubLogin && !card?.island) return []
  const note = el("div", "whale-public")
  const parts = [tr("名片上的鲸屿")]
  if (card.island) parts.push(islandName(card.island.serialNo))
  if (card.githubLogin) parts.push("@" + maskSecrets(card.githubLogin))
  const status = state.hostingPending
    ? tr("名片状态尚未同步，请收发信件。")
    : state.hidden
      ? tr("隐身中，解除后随名片公开")
      : tr("已随名片公开")
  note.append(el("strong", "", parts.join(" · ")), hint(status))
  return [note]
}

export function publicationScope(state: State) {
  return state.card?.githubLogin ? [...cardIdentity(state), hint(publicFields())] : []
}

export function islandChoice(state: State) {
  const claim = state.claimedIsland
  const included = !!state.card?.githubLogin
  const choice = el("input")
  choice.type = "checkbox"
  const fields: HTMLElement[] = []
  if (claim?.verified) {
    choice.checked =
      included && claim.serialNo === state.card?.island?.serialNo && state.card.githubLogin === claim.login
    const label = el("label", "whale-choice")
    label.append(choice, el("span", "", tr("在名片上公开鲸屿和 GitHub 身份") + " · " + identity(claim)))
    fields.push(label)
  }
  return {
    fields,
    review() {
      if (choice.checked && claim)
        return [el("strong", "", identity(claim)), hint(authorize()), hint(publicFields())]
      return included ? [hint(withdraw())] : []
    },
    input() {
      if (choice.checked && claim)
        return { on: true, fishId: state.fishId, accountId: claim.accountId, login: claim.login, consent: true }
      return included || claim ? { on: false } : {}
    },
  }
}

function manage(sheet: Sheet, state: State, run: Run) {
  const account = whaleAccount(sheet, show)
  const repository = act(
    tr("去 GitHub 仓库点颗 Star"),
    async () => {
      try {
        await OpenCommunityLink("https://github.com/ccch1mneyyy/dsh-go")
      } catch {
        if (sheet.dialog.open) sheet.error.textContent = tr("无法打开该链接。")
      }
    },
    "",
    ExternalLink,
  )

  function show(session?: Account) {
    const claim = state.claimedIsland
    const rows: HTMLElement[] = [banner(state)]
    const existing = cardIdentity(state)
    if (existing.length) {
      rows.push(
        ...existing,
        act(
          tr("从名片撤下身份"),
          () => {
            sheet.show(
              ...cardIdentity(state),
              hint(withdraw()),
              hint(
                state.hidden
                  ? tr("隐身时只保存到本机，解除隐身后将发布这张名片。")
                  : tr("名片将上传至 go.chimneys.ai，并通知现有邻居。请勿填写私密信息。"),
              ),
              row(
                act(tr("取消"), () => show(session)),
                act(tr("从名片撤下身份"), () => run("islandUnpublish", { fishId: state.fishId }), "danger"),
              ),
            )
          },
          "danger",
        ),
      )
    } else if (state.hostingPending) rows.push(hint(tr("名片状态尚未同步，请收发信件。")))
    else if (claim) rows.push(hint(tr("名片不含鲸屿身份")))
    if (claim?.verified) rows.push(hint(tr("编辑名片时可选择公开鲸屿身份。")))
    const total = state.totalClaimed
    const stats = act(tr("查询申领总数"), () =>
      run("islandStats", {}, result => {
        state = result
        show(session)
      }),
    )
    rows.push(
      hint(tr("在 GitHub 给 ccch1mneyyy/dsh-go 点 Star，再回来核验。每个账号对应一个固定编号。")),
      row(repository, stats),
      total != null ? hint(tr("全球已申领 {0} 座", total)) : el("small", "", "go.chimneys.ai"),
    )
    if (!session) rows.push(act(tr("重试"), account.refresh))
    else if (!session.accountId) rows.push(act(tr("同意并登录 GitHub"), account.login, "primary"))
    else {
      const { accountId, login } = session
      const same = claim?.accountId === accountId
      const confirm = () => {
        const details = [
          el("strong", "", "GitHub · @" + maskSecrets(login!)),
          hint(authorize()),
          hint(
            tr(
              "服务将记录 GitHub 数字 ID、用户名、编号、外观和申领时间。此处无法删除申领记录。名片不会自动更改。",
            ),
          ),
        ]
        if (claim && !same)
          details.push(el("p", "problem", tr("本机将改用新账号的鲸屿，原名片上的身份需另外撤下。")))
        sheet.show(
          ...details,
          row(
            act(tr("返回"), () => show(session)),
            act(
              tr("核验并申领"),
              () => {
                run("islandClaim", { fishId: state.fishId, accountId, login, consent: true }, result => {
                  state = result
                  show(session)
                })
              },
              "primary",
            ),
          ),
        )
      }
      rows.push(
        row(el("strong", "", "GitHub · @" + maskSecrets(login!)), act(tr("退出登录"), account.logout)),
        act(same ? tr("重新核验") : tr("申领鲸屿"), confirm, "primary"),
      )
    }
    sheet.show(...rows)
  }
  sheet.show(hint(tr("正在加载…")))
  void account.refresh()
}
