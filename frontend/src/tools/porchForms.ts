import { locale, tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { el } from "../ui"
import { field, row } from "./common"
import { islandChoice } from "./whale"
import {
  act,
  failure,
  giftName,
  gifts,
  hint,
  profile,
  transcript,
  type Card,
  type State,
  type Visit,
} from "./porchView"

export interface Sheet {
  dialog: HTMLDialogElement
  show: (...nodes: HTMLElement[]) => void
  error: HTMLElement
}

export type Result = State & {
  draft: Card
  preview: Card
  expiresAt: number
}

export type Run = (action: string, input?: Record<string, unknown>, after?: (result: Result) => void) => void

export function publication() {
  return tr("名片将上传至 go.chimneys.ai，并通知现有邻居。请勿填写私密信息。")
}

function labeled(label: string, control: HTMLElement) {
  const node = el("label", "porch-field", label)
  node.append(control)
  return node
}

function editor(title: string, text: string, max: number, graphemes = false) {
  const input = field(title, "text", text)
  const count = el("small")
  const label = labeled(title, input)
  label.append(count)
  const segmenter = graphemes && typeof Intl.Segmenter === "function" ? new Intl.Segmenter(locale()) : null
  function update() {
    const value = input.value
    const length = segmenter ? [...segmenter.segment(value)].length : [...value].length
    count.textContent = length + " / " + max
    count.classList.toggle("problem", length > max)
    input.setAttribute("aria-invalid", String(length > max))
    return length <= max
  }
  input.oninput = update
  update()
  return { input, label, valid: update }
}

// Reuse only this page's input elements. The address and key never enter a
// confirmation message, URL, preference or saved card.
export function modelForm(run: Run, changed: () => void) {
  const endpoint = field(tr("OpenAI 兼容地址"), "url")
  const model = field(tr("模型名称"))
  const key = field(tr("API 密钥（可选）"), "password")
  key.autocomplete = "new-password"
  endpoint.oninput = () => {
    key.value = ""
    changed()
  }
  model.oninput = key.oninput = changed
  const connection = el("section", "porch-model")
  connection.append(
    el("strong", "", tr("模型连接")),
    endpoint,
    model,
    key,
    hint(tr("仅支持 HTTPS 或本机 HTTP。密钥只发给所填模型地址，离开门廊即清除。")),
  )

  function read() {
    const channel = { endpoint: endpoint.value.trim(), model: model.value.trim(), key: key.value.trim() }
    if (channel.endpoint && channel.model && endpoint.validity.valid) return channel
  }
  function generate(
    sheet: Sheet,
    action: "draft" | "visit" | "continue",
    input: Record<string, unknown>,
    after?: (value: Result) => void,
  ) {
    const channel = read()
    if (!channel) {
      sheet.error.textContent = failure("noModel")
      return
    }
    run(action, { ...input, channel, lang: locale() }, after)
  }
  return {
    connection,
    read,
    generate,
    clear() {
      key.value = model.value = endpoint.value = ""
    },
  }
}

type Model = ReturnType<typeof modelForm>

export function editCard(sheet: Sheet, state: State, run: Run, model: Model) {
  const island = islandChoice(state)
  function edit(card?: Card) {
    const fish = editor(tr("她的名字"), card?.fishName ?? "", 24)
    const owner = editor(tr("你的称呼"), card?.ownerAlias ?? "", 24)
    const intro = editor(tr("一句话介绍"), card?.publicPersona ?? "", 60)
    const tags = editor(tr("兴趣标签"), card?.tags?.join(" ") ?? "", 40)
    tags.input.placeholder = tr("用空格分隔，最多 3 个，每个 12 字以内")
    const greeting = editor(tr("进门的招呼"), card?.greetingLine ?? "", 30)
    const fields = [fish, owner, intro, tags, greeting]
    function review(draft: boolean) {
      const value: Card = {
        fishId: state.fishId,
        fishName: fish.input.value.trim(),
        ownerAlias: owner.input.value.trim(),
        publicPersona: intro.input.value.trim(),
        tags: tags.input.value.split(/[\s,，、]+/).filter(Boolean),
        greetingLine: greeting.input.value.trim(),
      }
      if (!value.fishName) {
        sheet.error.textContent = tr("请先填写伙伴名字。")
        fish.input.focus()
        return
      }
      if (!fields.every(f => f.valid()) || value.tags.length > 3 || value.tags.some(tag => [...tag].length > 12)) {
        sheet.error.textContent = failure("cardInvalid")
        return
      }
      if (fields.some(({ input }) => maskSecrets(input.value) !== input.value)) {
        sheet.error.textContent = failure("privateText")
        return
      }
      const back = act(tr("返回"), () => edit(value))
      if (draft) {
        sheet.show(
          profile(value),
          hint(tr("模型将收到上面的名片内容，可能产生费用。生成的草稿不会自动发布。")),
          model.connection,
          row(
            back,
            act(
              tr("替她草拟一张"),
              () => model.generate(sheet, "draft", { card: value }, result => edit(result.draft)),
              "primary",
            ),
          ),
        )
      } else {
        const identity = island.input()
        sheet.show(
          profile(value),
          ...island.review(),
          hint(
            !state.hidden
              ? publication()
              : identity.on
                ? tr("隐身中，解除后随名片公开")
                : tr("隐身时只保存到本机，解除隐身后将发布这张名片。"),
          ),
          row(
            back,
            act(
              state.hidden ? tr("保存到本机") : tr("确认发布"),
              () => run("publish", { card: value, ...identity }),
              "primary",
            ),
          ),
        )
      }
    }
    sheet.show(
      ...fields.map(f => f.label),
      ...island.fields,
      row(
        act(tr("替她草拟一张"), () => review(true)),
        act(tr("核对内容"), () => review(false), "primary"),
      ),
    )
  }
  edit(state.card)
}

export function visitDetails(visit: Visit) {
  const { peer, role, note, guestGift, hostGift, gift, own: mine } = visit
  const details = el("div", "porch-dialogue")
  const guest = role === "guest" ? mine : peer
  const host = role === "guest" ? peer : mine
  const presents = [giftName(guestGift || gift), giftName(hostGift)].filter(Boolean)
  if (presents.length) details.append(hint(tr("互换伴手礼") + " · " + presents.join(" · ")))
  if (note) details.append(el("p", "", maskSecrets(note)))
  details.append(transcript(visit.transcript, guest, host))
  return details
}

export function prepareVisit(sheet: Sheet, model: Model, mine: Card, peer: Card, current?: Visit) {
  const note = editor(tr("顺便带句话"), "", 40, true)
  const gift = el("select")
  for (const code of Object.keys(gifts)) gift.add(new Option(gifts[code], code))
  const info = current ? [visitDetails(current)] : [labeled(tr("带一份小伴手礼"), gift), note.label]
  function generate() {
    if (current) return model.generate(sheet, "continue", { id: current.id })
    const message = note.input.value.trim()
    if (!note.valid() || maskSecrets(message) !== message) {
      sheet.error.textContent = failure(note.valid() ? "privateText" : "tooLarge")
      return
    }
    model.generate(sheet, "visit", { fishId: peer.fishId, gift: gift.value, note: message })
  }
  let label = current ? tr("生成并发送") : tr("出发去串门")
  let notice = tr(
    "模型将收到双方名片、礼物、留言和本次串门对话，可能产生费用。会自动向这位邻居发送生成的回复或明信片。",
  )
  if (current?.phase === "fallback") {
    label = tr("补全对话")
    notice = tr(
      "模型将根据双方名片、礼物、留言和本次对话补全缺失的内容，可能产生费用。之后需再次确认才会寄出明信片。",
    )
  } else if (current?.phase === "closed" && current.role === "host") {
    label = tr("整理手账")
    notice = tr("模型将收到双方名片、礼物、留言和本次对话，可能产生费用。这次只生成本机手账，不寄给邻居。")
  }
  sheet.show(
    profile(peer),
    profile(mine),
    ...info,
    model.connection,
    hint(notice),
    row(act(label, generate, "primary")),
  )
}

export function settings(
  state: State,
  change: (action: "receiveGuests" | "sharePulse" | "hidden") => void,
  run: Run,
) {
  const section = el("section", "porch-settings tool-card")

  function toggle(title: string, action: "receiveGuests" | "sharePulse" | "hidden", disabled = false) {
    const enabled = state[action]
    const toggle = act(enabled ? tr("停用") : tr("启用"), () => change(action))
    toggle.setAttribute("aria-label", title + " · " + toggle.textContent)
    toggle.disabled = disabled
    section.append(row(el("strong", "", title), el("small", "", enabled ? tr("已启用") : tr("未启用")), toggle))
  }
  function cap(title: string, action: "hostDailyCap" | "perNeighborDailyCap", values: number[]) {
    const select = el("select")
    select.add(new Option(tr("不限"), ""))
    for (const v of values) select.add(new Option(String(v), String(v)))
    const saved = String(state[action] ?? "")
    select.value = saved
    select.onchange = () => {
      const value = select.value
      select.value = saved
      run(action, { cap: value ? Number(value) : null })
    }
    section.append(labeled(title, select))
  }
  toggle(tr("深潜隐身"), "hidden")
  toggle(
    tr("参与同频统计"),
    "sharePulse",
    !state.sharePulse && (state.hidden || !state.card || state.hostingPending),
  )
  section.append(hint(tr("门廊在前台且未隐身时，每 3 分钟向 go.chimneys.ai 发送匿名心跳。")))
  toggle(tr("她自己接待客人"), "receiveGuests")
  section.append(hint(tr("每次调用模型前都要确认。关闭后，新访客可在对方设备上完成串门。")))
  if (state.receiveGuests) {
    cap(tr("每天最多亲自接待"), "hostDailyCap", [3, 5, 10])
    section.append(hint(tr("超出的客人照样能来，这趟由对方的伙伴在她自己那边走完，不用你的额度。")))
  }
  cap(tr("同一位邻居，每天最多去"), "perNeighborDailyCap", [1, 2, 3])
  return section
}
