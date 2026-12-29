import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type {
  Card,
  Chat,
  PackCardOffer,
  PackCardOptions,
  PackCardPreview,
  PackCardRequest,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { row } from "./common"
import { tavernError } from "./tavernError"
import "./tavernPacks.css"

const scopes = translatedLabels({ global: "全局玩法包", character: "角色玩法包", chat: "对话玩法包" })
const kinds = translatedLabels({ lorebook: "世界书", regex: "正则规则", asset: "图片", cast: "清单角色" })
const imageUses = translatedLabels({
  background: "背景图片",
  cast: "清单角色图片",
  shared: "背景与清单角色共用的图片",
})
const stale = "tavern/pack-card-stale"

function check(label: string, style: string, changed: () => void) {
  const input = el("input", style)
  input.type = "checkbox"
  input.onchange = changed
  const element = el("label")
  element.append(input, el("span", "", label))
  return { input, element }
}

function summary(result: PackCardPreview, definitions: number, selected: PackCardOffer[], copyCard: boolean) {
  const count = (kind: string) => selected.reduce((n, x) => n + (x.kind === kind ? x.entries : 0), 0)
  // One offer per pack resource. The host card has a separate consent for all its images.
  const packImages = selected.filter(x => x.kind === "asset").length
  if (
    !result.previewId ||
    result.definitions !== definitions ||
    result.books !== selected.filter(x => x.kind === "lorebook").length ||
    result.entries !== count("lorebook") ||
    result.regexes !== count("regex") ||
    result.cast !== count("cast") ||
    !Number.isSafeInteger(result.images) ||
    (copyCard ? result.images <= packImages : result.images !== packImages)
  )
    throw new Error(stale)
  return [
    ...(result.cast ? [el("strong", "", tr("清单角色 · {0}", result.cast))] : []),
    el("strong", "", tr("世界书 {0} 本 · 条目 {1} 条", result.books, result.entries)),
    el("strong", "", tr("正则规则 {0} 条 · 图片 {1} 张", result.regexes, result.images)),
    el("p", "muted", tr("世界书和正则只统计所选包资源，图片包含角色卡图片。")),
    el("p", "", tr("角色原文、声明和资源可能含私密信息。请确认有权分享后再导出。")),
  ]
}

export function packCard(dialog: HTMLDialogElement, card: Card, chat?: Chat) {
  dialog.classList.add("tavern-packs", "tavern-pack-card")
  const fields = el("fieldset", "tavern-library")
  const reload = button(tr("重新读取"), undefined, "tavern-pack-card-reload")
  const preview = button(tr("预览"), undefined, "tavern-pack-card-preview")
  const save = button(tr("确认导出"), undefined, "primary tavern-pack-card-save")
  const scope = check(tr("纳入当前对话的玩法包绑定"), "tavern-pack-card-chat", load)
  const media = check(tr("允许复制角色卡引用的图片（必需）"), "tavern-pack-card-media", changed)
  const definitions = el("p")
  const choices = el("div", "tavern-pack-card-resources")
  const findings = el("section", "tool-list")
  findings.setAttribute("aria-live", "polite")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  let revision = 0
  let source: PackCardOptions | undefined
  let offers: { offer: PackCardOffer; input: HTMLInputElement }[] = []
  let reviewed: { request: PackCardRequest; previewId: string } | undefined

  function changed() {
    revision++
    reviewed = undefined
    save.disabled = findings.hidden = true
    findings.replaceChildren()
    const missing =
      (source?.cardMedia && !media.input.checked) || offers.some(x => x.offer.required && !x.input.checked)
    const empty = !source?.definitions && !offers.some(x => x.input.checked)
    preview.disabled = !source || missing || empty
    status.textContent = missing ? tr("请勾选全部必需项。") : empty ? tr("请至少选择一项玩法包资源。") : ""
  }

  function reset() {
    source = undefined
    reload.disabled = false
    offers = []
    media.element.remove()
    media.input.checked = false
    definitions.textContent = ""
    choices.replaceChildren()
    changed()
  }

  const currentChat = () => (chat && !chat.group && scope.input.checked ? chat.id : "")
  const active = (r: number) => dialog.open && revision === r

  async function load() {
    if (!dialog.open || fields.disabled) return
    reset()
    const current = revision
    const chatId = currentChat()
    reload.disabled = true
    status.textContent = tr("正在加载…")
    try {
      const options = await service.TavernPackCardSources(card.id, chatId)
      if (!active(current)) return
      if (!options.sourceId || !Number.isSafeInteger(options.definitions) || options.definitions < 0)
        throw new Error(stale)
      if (!options.definitions && !options.offers?.length) throw new Error("tavern/pack-card-empty")
      const ids = new Set<string>()
      const cast = options.offers?.some(x => x.kind === "cast")
      offers = (options.offers ?? []).map((offer, i) => {
        const kind = kinds[offer.kind]
        const area = scopes[offer.scope]
        if (
          !kind ||
          !area ||
          (!chatId && offer.scope === "chat") ||
          !Number.isSafeInteger(offer.entries) ||
          offer.entries < 0 ||
          (offer.kind === "cast" && (!offer.required || !offer.entries)) ||
          (offer.kind === "asset" && !offer.required) ||
          (offer.imageUse && (offer.kind !== "asset" || !imageUses[offer.imageUse])) ||
          (!cast && (offer.imageUse === "cast" || offer.imageUse === "shared")) ||
          !offer.id ||
          ids.has(offer.id)
        )
          throw new Error(stale)
        ids.add(offer.id)
        let detail = kind
        if (offer.kind === "cast") detail = tr("清单角色 · {0}", offer.entries)
        else if (offer.imageUse) detail = imageUses[offer.imageUse]
        else if (offer.kind !== "asset") detail += " · " + tr("条目 {0}", offer.entries)
        const label = tr("资源 {0} · {1} · {2}", i + 1, area, detail)
        const choice = check(
          offer.required ? tr("{0}（必需）", label) : label,
          "tavern-pack-card-resource",
          changed,
        )
        choices.append(choice.element)
        if (offer.kind === "cast")
          choices.append(
            el(
              "p",
              "muted",
              tr(
                "整组导出包内原始角色声明，包含成员自带的世界书和深度提示。不包含已创建角色的本地修改、对话或关联记录。",
              ),
            ),
          )
        return { offer, input: choice.input }
      })
      if (offers.some(x => x.offer.kind === "asset"))
        choices.append(el("p", "muted", tr("所选图片将嵌入导出的角色卡。同一包资源用在多处时只计一张。")))
      source = options
      reload.disabled = false
      definitions.textContent = tr("生效的玩法包声明来源 · {0}", options.definitions)
      if (options.cardMedia) choices.before(media.element)
      changed()
    } catch (error) {
      if (!active(current)) return
      reset()
      status.textContent = tavernError(error, "codes-only")
    }
  }

  preview.onclick = async () => {
    if (!source || !dialog.open || fields.disabled || preview.disabled) return
    changed()
    if (preview.disabled) return
    const current = revision
    const selected = offers.filter(x => x.input.checked).map(x => x.offer)
    const request: PackCardRequest = {
      cardId: card.id,
      chatId: currentChat(),
      sourceId: source.sourceId,
      resourceIds: selected.map(x => x.id),
      copyCardMedia: source.cardMedia && media.input.checked,
    }
    preview.disabled = true
    status.textContent = tr("正在加载…")
    try {
      const result = await service.TavernPreviewPackCard(request)
      if (!active(current)) return
      findings.replaceChildren(...summary(result, source.definitions, selected, request.copyCardMedia))
      reviewed = { request, previewId: result.previewId }
      preview.disabled = save.disabled = findings.hidden = false
      status.textContent = ""
    } catch (error) {
      if (!active(current)) return
      reset()
      status.textContent = tavernError(error, "codes-only")
    }
  }

  save.onclick = async () => {
    if (!dialog.open || fields.disabled || !reviewed) return
    fields.disabled = true
    status.textContent = tr("正在导出 · {0}", "V3 JSON")
    try {
      const written = await service.TavernExportPackCard(reviewed.request, reviewed.previewId)
      if (!dialog.open) return
      if (written) changed()
      status.textContent = written ? tr("角色卡已导出") : tr("已取消。")
    } catch (error) {
      if (!dialog.open) return
      reset()
      status.textContent = tavernError(error, "codes-only")
    } finally {
      fields.disabled = false
    }
  }

  fields.append(
    el("strong", "", maskSecrets(card.name)),
    el(
      "p",
      "",
      tr("导出独立的 V3 JSON 角色卡，包含角色原文、有效玩法声明和勾选资源。不会导出聊天记录、绑定或执行授权。"),
    ),
    el("p", "muted", tr("声明按全局、角色、对话的顺序覆盖。勾选的资源合并到角色卡，已停用的项目保持停用。")),
  )
  if (chat && !chat.group) fields.append(scope.element)
  if (chat?.group) fields.append(el("p", "muted", tr("群聊只使用全局和当前角色的玩法包绑定。")))
  fields.append(row(reload), definitions, choices, findings, status, row(preview, save))
  dialog.append(fields)
  reload.onclick = load
  dialog.showModal()
  void load()
}
