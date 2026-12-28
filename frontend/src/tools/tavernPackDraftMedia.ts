import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type {
  PackAuthorDraft,
  PackDraftAsset,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { locale, tr, translatedLabels } from "../i18n"
import { button, el } from "../ui"
import { tavernError } from "./tavernError"

const imageKinds = translatedLabels({ icon: "头像", background: "背景图", emotion: "表情", other: "其他" })

function imageLabel(asset: PackDraftAsset, number: number) {
  const kind = imageKinds[asset.kind]
  const format = asset.format === "jpg" ? "JPEG" : asset.format === "png" ? "PNG" : ""
  if (!kind || !format || !Number.isSafeInteger(asset.size) || asset.size <= 0)
    throw new Error("tavern/pack-draft-media")
  return tr(
    "图片 {0} · {1} · {2} · {3}",
    number,
    kind,
    format,
    tr("{0} 字节", asset.size.toLocaleString(locale())),
  )
}

export function packDraftMedia(dialog: HTMLDialogElement, cardID: string, changed: () => void) {
  const panel = el("section", "tool-list tavern-pack-media")
  const load = button(tr("检查可用媒体"), undefined, "tavern-pack-draft-media-load")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const list = el("div", "tavern-pack-images")
  panel.append(load, status, list)
  let source: PackAuthorDraft | undefined
  let revision = 0
  let choices: { asset: PackDraftAsset; input: HTMLInputElement }[] = []

  function clear() {
    revision++
    load.disabled = false
    choices = []
    status.textContent = ""
    list.replaceChildren()
  }

  load.onclick = async () => {
    if (!dialog.open || load.disabled) return
    clear()
    const current = revision
    load.disabled = true
    status.textContent = tr("正在加载…")
    changed()
    try {
      const assets = await service.TavernPackDraftMedia(cardID, source?.id ?? "", source?.revision ?? 0)
      if (!dialog.open || current !== revision) return
      const seen = new Set<string>()
      const fragment = document.createDocumentFragment()
      choices = (assets ?? []).map((asset, i) => {
        if (typeof asset?.id !== "string" || !asset.id || seen.has(asset.id))
          throw new Error("tavern/pack-draft-media")
        seen.add(asset.id)
        const input = el("input", "tavern-pack-draft-media")
        input.type = "checkbox"
        input.onchange = changed
        const label = el("label")
        label.append(input, el("span", "", imageLabel(asset, i + 1)))
        fragment.append(label)
        return { asset, input }
      })
      list.append(fragment)
      status.textContent = choices.length
        ? tr(
            "仅复制勾选的主卡内嵌图片。支持的引用会自动关联，玩法声明原文保持不变。切换来源或重新检查会清空图片选择。",
          )
        : tr("此来源没有可导出的内嵌图片。")
    } catch (error) {
      if (dialog.open && current === revision) status.textContent = tavernError(error, "codes-only")
    } finally {
      if (dialog.open && current === revision) {
        load.disabled = false
        load.textContent = tr("重新检查")
        changed()
      }
    }
  }

  return {
    panel,
    select(next?: PackAuthorDraft) {
      if (source === next) return
      source = next
      clear()
      load.textContent = tr("检查可用媒体")
    },
    get pending() {
      return load.disabled
    },
    get available() {
      return choices.length > 0
    },
    get selected() {
      return choices.filter(item => item.input.checked).map(item => item.asset)
    },
  }
}
