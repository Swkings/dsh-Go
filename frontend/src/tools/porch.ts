import { BookHeart, Copy, Mail, Mailbox, Pencil, RefreshCw, Users } from "lucide"
import { Porch } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { locale, tr } from "../i18n"
import { maskSecrets } from "../privacy"
import type { Tool } from "../shell"
import { el, modal } from "../ui"
import { field, row } from "./common"
import { automaticNotice, paceSettings, type AutoConsent } from "./autoVisit"
import { whalePanel, cardIdentity, publicationScope } from "./whale"
import { whaleScene } from "./whaleScene"
import { editCard, modelForm, prepareVisit, publication, settings, visitDetails, type Result } from "./porchForms"
import {
  act,
  date,
  failure,
  giftName,
  hint,
  islandStamp,
  mail,
  name,
  neighbors,
  profile,
  title,
  transcript,
  type Card,
  type Island,
  type Postcard,
  type Visit,
} from "./porchView"
import "./porch.css"

export const porch: Tool = {
  id: "porch",
  get label() {
    return tr("门廊")
  },
  get group() {
    return tr("生活")
  },
  icon: Mailbox,
  mount(root) {
    const page = el("fieldset", "porch")
    const message = el("p", "problem")
    message.setAttribute("role", "alert")
    const progress = el("small")
    progress.setAttribute("role", "status")
    const pulse = el("small")
    const sync = act(
      tr("收发信件"),
      () =>
        confirm(
          tr("收发信件"),
          tr("收取来信，自动回应结契请求，并投递此前确认的名片变更和待发信件。不会调用模型。"),
          () => run("sync"),
        ),
      "",
      RefreshCw,
    )
    sync.hidden = true
    const header = row(el("h2", "", tr("门廊")), pulse, progress, sync)
    const search = field(tr("找邻居：名字、称呼或标签"), "search")
    const model = modelForm(run, revoke)
    const autoStatus = el("small")
    autoStatus.setAttribute("role", "status")
    const check = act(tr("收发信件并检查串门"), () =>
      confirm(tr("收发信件并检查串门"), automaticNotice(), checkVisits),
    )
    const disableVisits = act(tr("停用自动串门"), revoke, "danger")
    const banner = row(el("strong", "", tr("本页自动串门已启用")), autoStatus, check, disableVisits)
    banner.classList.add("porch-auto")
    const area = el("div", "tool-list")
    root.append(header, message, page)
    let state: Result
    let tab = "inbox"
    let active = true
    let pending: ReturnType<typeof Porch> | undefined
    let stop: (() => void) | undefined
    let popup: HTMLDialogElement | undefined
    let closeScene: (() => void) | undefined
    let consent: AutoConsent | undefined
    let stopAuto: (() => void) | undefined

    function revoke() {
      if (!consent) return
      consent = undefined
      stopAuto?.()
      autoStatus.textContent = ""
      if (active) drawPrefs()
    }

    function checkVisits() {
      if (!active || pending || document.hidden || !consent) return
      const input = consent(state)
      const dialog = popup
      popup = undefined
      dialog?.close()
      if (!input) {
        model.clear()
        revoke()
        message.textContent = failure("noModel")
        return
      }
      if (dialog) disableVisits.focus()
      autoStatus.textContent = ""
      void run("autoSync", { ...input, lang: locale() })
    }

    function viewIsland(island?: Island) {
      closeScene?.()
      closeScene = whaleScene(island)
    }

    function open(label: string) {
      popup?.close()
      const d = (popup = modal(label))
      d.className = "porch-sheet"
      const form = el("fieldset")
      const error = el("p", "problem")
      error.setAttribute("role", "alert")
      const stopButton = act(tr("停止生成"), () => stop?.(), "danger")
      stopButton.hidden = true
      d.append(form, error, stopButton)
      d.addEventListener("close", () => {
        if (popup !== d) return
        popup = undefined
        stop?.()
      })
      d.showModal()
      function show(...items: HTMLElement[]) {
        error.textContent = ""
        form.replaceChildren(...items)
        d.scrollTop = 0
        form.querySelector<HTMLElement>("input, select, button")?.focus()
      }
      return { show, error, dialog: d }
    }

    function confirm(
      label: string,
      text: string,
      accept: () => void,
      style = "primary",
      ...review: HTMLElement[]
    ) {
      const sheet = open(label)
      sheet.show(
        ...review,
        hint(text),
        row(
          act(tr("取消"), () => popup?.close()),
          act(tr("确定"), accept, style),
        ),
      )
    }

    async function run(action: string, input: Record<string, unknown> = {}, after?: (value: Result) => void) {
      if (!active || pending) return
      const d = popup
      if (d && !d.open) return
      const error = d?.querySelector<HTMLElement>(":scope > .problem") ?? message
      const form = d?.querySelector("fieldset")
      const stopButton = d?.querySelector<HTMLButtonElement>(":scope > button")
      const automatic = action === "autoSync"
      const generating = action === "draft" || action === "continue" || action === "visit" || automatic
      if (["hidden", "pace", "publish", "islandUnpublish"].includes(action)) revoke()
      page.disabled = sync.disabled = check.disabled = true
      if (form) form.disabled = true
      progress.textContent = generating && !automatic ? tr("正在生成…") : tr("正在处理…")
      error.textContent = ""
      let cancelled = false
      let stale = false
      let checking = false
      let autoError = ""
      const request = (pending = Porch(action, input))
      if (generating) {
        if (stopButton) stopButton.hidden = stopButton.disabled = false
        stop = () => {
          if (cancelled) return
          cancelled = true
          if (stopButton) stopButton.disabled = true
          void request.cancel()
        }
        if (automatic) stopAuto = stop
      }
      try {
        let value = await request
        stop = stopAuto = undefined
        if (!active || cancelled) return
        if (action === "pace" && (value?.fishId !== input.fishId || value?.visitDays !== input.days))
          throw new Error("social/stale")
        if (action === "islandClaim" || action === "islandUnpublish" || (action === "publish" && "on" in input)) {
          checking = true
          const verified = await Porch("state", {})
          if (!active) return
          if (!verified || verified.fishId !== state.fishId) throw new Error()
          if (action === "islandClaim") {
            if (
              verified.claimedIsland?.accountId !== input.accountId ||
              verified.claimedIsland?.serialNo !== value?.claimedIsland?.serialNo
            )
              throw new Error()
          } else if (
            !verified.card ||
            (input.on === true
              ? verified.card.githubLogin !== input.login ||
                verified.card.island?.serialNo !== state.claimedIsland?.serialNo
              : verified.card.githubLogin || verified.card.island)
          )
            throw new Error()
          value = { ...verified, issue: value?.issue }
          checking = false
        }
        if (state && state.fishId !== value?.fishId) model.clear()
        state = value as Result
        if (consent && !consent(state)) revoke()
        if (automatic && consent) autoStatus.textContent = state.autoVisited ? tr("已出发") : tr("本次未出发")
        if (action === "accept") tab = "neighbors"
        draw()
        message.textContent = state.issue ? failure(state.issue) : ""
        if (!d || d.open) {
          if (after) after(state)
          else d?.close()
        }
      } catch (e) {
        if (!active || cancelled) return
        if (checking) {
          d?.close()
          popup = undefined
          message.textContent = tr("本机未能核对更改。请刷新后再操作。")
          page.replaceChildren(act(tr("刷新"), () => run("state")))
          sync.hidden = true
          return
        }
        stale = action !== "state" && (e instanceof Error ? e.message : e) === "social/stale"
        if (stale) return
        if (automatic) {
          autoError = failure(e)
          return
        }
        const problem = failure(e)
        if (d?.open) error.textContent = problem
        else message.textContent = problem
        if (action === "state") page.replaceChildren(act(tr("重试"), () => run("state")))
      } finally {
        pending = stop = stopAuto = undefined
        page.disabled = sync.disabled = check.disabled = false
        if (form) form.disabled = false
        if (stopButton) stopButton.hidden = true
        progress.textContent = ""
        if (active && (autoError || stale || (cancelled && action !== "draft"))) {
          revoke()
          d?.close()
          popup = undefined
          page.replaceChildren()
          sync.hidden = true
          void run("state", {}, () => {
            message.textContent =
              autoError ||
              (stale ? tr("名片或门廊状态已变更，已重新读取。请核对后再操作。") : tr("请先收发信件核对串门进度。"))
          })
        } else if (active && cancelled && d?.open) error.textContent = tr("已停止生成")
      }
    }

    function issueInvite() {
      confirm(
        tr("结契码"),
        tr(
          "结契码将复制到系统剪贴板，30 分钟内可多人使用。持有者可请求成为邻居，收信时会自动回应。仅分享给信任的人。",
        ),
        () => {
          run("invite", {}, ({ expiresAt }) =>
            open(tr("已复制")).show(
              hint(tr("{0} 到期", date(expiresAt))),
              hint(tr("请收发信件查看最新回应。")),
              act(tr("知道了"), () => popup?.close()),
            ),
          )
        },
      )
    }

    function preview() {
      confirm(
        tr("结契新邻居"),
        tr("从剪贴板读取结契码，向 go.chimneys.ai 查询对方名片。确认前不会发送结契请求。"),
        () => {
          run("preview", {}, ({ preview, card }) => {
            const sheet = open(tr("收到一个结契码"))
            sheet.show(
              profile(preview),
              hint(tr("结契以后，你们的伙伴就能互相串门、寄明信片。")),
              el("strong", "", tr("外出名片")),
              profile(card!),
              row(
                act(tr("取消"), () => popup?.close()),
                act(tr("发送名片和结契请求"), () => run("accept", { fishId: preview.fishId }), "primary"),
              ),
            )
          })
        },
      )
    }

    function setting(action: "hidden" | "sharePulse" | "receiveGuests") {
      const on = !state[action]
      const apply = () => run(action, { on })
      if (action === "hidden" && state.card) {
        if (on) confirm(tr("深潜隐身"), tr("将请求撤下名片并停止心跳。已发送的内容无法收回。"), apply)
        else
          confirm(tr("确认发布"), publication(), apply, "primary", profile(state.card), ...publicationScope(state))
      } else if (action === "sharePulse" && on) {
        confirm(tr("参与同频统计"), tr("门廊在前台且未隐身时，每 3 分钟向 go.chimneys.ai 发送匿名心跳。"), apply)
      } else apply()
    }

    function start(peer: Card) {
      prepareVisit(open(tr("收拾行囊")), model, state.card!, peer)
    }

    function neighbor(
      action: "pin" | "remove" | "block" | "dismiss" | "visit" | "island",
      peer: Card,
      on?: boolean,
    ) {
      const fishId = peer.fishId
      switch (action) {
        case "island":
          return viewIsland(peer.island)
        case "visit":
          return start(peer)
        case "pin":
          return run(action, { fishId, on })
        case "dismiss":
          return confirm(
            tr("移除"),
            tr("只移除本机记录，无法收回已发出的请求。"),
            () => run(action, { fishId }),
            "danger",
            profile(peer),
          )
        default:
          return confirm(
            action === "block" ? tr("解除，并不再往来") : tr("解除结契"),
            tr("请核对双方名片。与这位邻居的串门和未投递消息将被清除，已保存的明信片会保留。"),
            () => run(action, { fishId }),
            "danger",
            profile(peer),
            profile(state.card!),
          )
      }
    }

    function visit(item: Visit) {
      const node = el("section", "tool-card")
      const peer = name(item.peer)
      const label =
        item.phase === "closed"
          ? tr("串门对话已结束，等待整理手账。")
          : item.needsReply
            ? tr("待回复")
            : tr("等{0}回话…", peer)
      node.append(row(el("h3", "", tr("正在串门") + " · " + peer), el("small", "", label)))
      if (item.phase === "fallback") node.append(hint(tr("串门超时或对方未接待，可让模型补全对话并寄出明信片。")))
      if (item.phase === "active") node.append(hint(tr("{0} 到期", date(item.deadline))))
      node.append(visitDetails(item))
      const actions = row()
      if (item.needsReply) {
        actions.append(
          act(tr("继续"), () => prepareVisit(open(tr("正在串门")), model, item.own, item.peer, item), "primary"),
        )
      } else actions.append(hint(tr("请收发信件查看最新回应。")))
      actions.append(
        act(
          tr("结束串门"),
          () =>
            confirm(
              tr("结束串门"),
              tr("将结束本机的串门，已发出的内容无法收回。"),
              () => run("cancelVisit", { id: item.id }),
              "danger",
              profile(item.peer),
            ),
          "danger",
        ),
      )
      node.append(actions)
      return node
    }

    function postcard(item: Postcard) {
      const sheet = open(title(item))
      const controls = row()
      const other = item.kind === "received" ? item.guest : item.host
      if (other.island) controls.append(act(tr("查看鲸屿"), () => viewIsland(other.island)))
      const peer = state.neighbors?.find(n => n.card.fishId === item.guest.fishId)
      if (!item.kept) controls.append(act(tr("收进手账本"), () => run("keep", { id: item.id })))
      else controls.append(el("small", "", tr("已在手账本里")))
      if (item.kind === "received" && peer && !state.hidden && state.card)
        controls.append(act(tr("派她回访"), () => start(peer.card), "primary"))
      sheet.show(
        hint(date(item.at)),
        ...islandStamp(other),
        el("div", "porch-report", maskSecrets(item.report)),
        hint([tr("互换伴手礼"), giftName(item.guestGift), giftName(item.hostGift)].filter(Boolean).join(" · ")),
        transcript(item.transcript, item.guest, item.host),
        controls,
      )
      if (!item.read) void run("read", { id: item.id }, () => {})
    }

    function drawArea() {
      const tabs = row()
      const posts = state.postcards ?? []
      const unread = posts.filter(p => !p.read).length
      for (const [key, label, symbol] of [
        ["inbox", tr("信箱"), Mail],
        ["journal", tr("手账本"), BookHeart],
        ["neighbors", tr("邻居"), Users],
      ] as const) {
        const b = act(
          label,
          () => {
            tab = key
            drawArea()
            area.querySelector<HTMLButtonElement>('[aria-pressed="true"]')?.focus()
          },
          "",
          symbol,
        )
        b.setAttribute("aria-pressed", String(tab === key))
        if (key === "inbox" && unread) b.append(el("small", "porch-tag", String(unread)))
        tabs.append(b)
      }
      area.replaceChildren(
        tabs,
        tab === "neighbors" ? neighbors(state, search, neighbor) : mail(posts, tab === "journal", postcard),
      )
    }

    const prefs = el("details", "porch-prefs")
    function drawPrefs() {
      sync.hidden = !state.card || !!consent
      if (!consent) banner.remove()
      else if (!banner.isConnected) page.before(banner)
      const pace = paceSettings(state, !!consent, model, open, run, (sheet, accepted) => {
        if (!active || pending || popup !== sheet.dialog || document.hidden) return
        consent = accepted
        drawPrefs()
        checkVisits()
      })
      prefs.replaceChildren(el("summary", "", tr("节奏与隐私")), pace, settings(state, setting, run))
    }

    function draw() {
      const mine = state.card
      const actions = row(
        act(
          mine ? tr("编辑") : tr("添加"),
          () => editCard(open(tr("外出名片")), state, run, model),
          mine ? "" : "primary",
          Pencil,
        ),
      )
      if (mine && !state.hidden && !state.hostingPending) {
        actions.append(act(tr("结契码"), issueInvite, "", Copy), act(tr("结契新邻居"), preview, "primary", Users))
      }
      const current = el("div", "porch-current")
      current.append(
        row(el("h3", "", tr("外出名片")), actions),
        mine ? profile(mine) : hint(tr("先让她穿好外出名片，邻居才认得她。")),
        ...cardIdentity(state),
      )
      if (state.hidden) current.append(hint(tr("深潜中 · 邻居暂时找不到你家")))
      if (state.hostingPending) current.append(el("p", "problem", tr("名片状态尚未同步，请收发信件。")))
      if (state.outbox) current.append(hint(tr("待投递消息") + " · " + state.outbox))
      drawArea()
      drawPrefs()
      page.replaceChildren(
        current,
        whalePanel(state, () => open(tr("鲸屿")), run, viewIsland),
        ...(state.visits ?? []).map(visit),
        area,
        prefs,
      )
      updatePulse()
    }

    let pulseRequest: ReturnType<typeof Porch> | undefined
    let interval: number | undefined
    function updatePulse() {
      if (
        !active ||
        document.hidden ||
        !state?.card ||
        state.hidden ||
        !state.sharePulse ||
        state.hostingPending
      ) {
        clearInterval(interval)
        interval = undefined
        const old = pulseRequest
        pulseRequest = undefined
        if (old) void old.cancel()
        pulse.textContent = ""
      } else if (interval === undefined) {
        interval = window.setInterval(checkPulse, 180000)
        void checkPulse()
      }
    }
    async function checkPulse() {
      if (pulseRequest || stop) return
      const request = (pulseRequest = Porch("pulse", {}))
      try {
        const result = await request
        if (request === pulseRequest)
          pulse.textContent = result?.pulse
            ? tr("此刻 {0} 位同频 · 今天 {1} 位来过海边", result.pulse.online, result.pulse.today)
            : failure(result?.issue)
      } catch (e) {
        if (request === pulseRequest) pulse.textContent = failure(e)
      } finally {
        if (request === pulseRequest) pulseRequest = undefined
      }
    }
    let wasHidden = document.hidden
    function visibility() {
      const resumed = wasHidden && !document.hidden
      wasHidden = document.hidden
      if (resumed && !popup && !document.querySelector("dialog[open]")) checkVisits()
      updatePulse()
    }
    document.addEventListener("visibilitychange", visibility)
    void run("state")
    return () => {
      active = false
      document.removeEventListener("visibilitychange", visibility)
      updatePulse()
      revoke()
      closeScene?.()
      popup?.close()
      stop?.()
      model.clear()
      search.value = ""
    }
  },
}
