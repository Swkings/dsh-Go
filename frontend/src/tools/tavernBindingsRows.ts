import { ArrowDown, ArrowUp } from "lucide"
import type { BoundPack, PackVersion } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, iconButton } from "../ui"
import { row } from "./common"
import { aliasesChanged, bindingRow, castChanged, type BindingRow } from "./tavernBindingsDraft"

export function bindingTag(id: string) {
  const text = maskSecrets(id)
  return "#" + (text.length > 12 ? text.slice(0, 6) + "…" + text.slice(-4) : text)
}

function summary(item: HTMLElement, bound: BoundPack) {
  if (bound.unavailable) item.append(el("p", "problem", tr("此版本不可用，请选择其他版本。")))
  else if (bound.enabled && !bound.removed)
    item.append(el("p", "", tr("启用后提供 {0} 本世界书和 {1} 条正则规则。", bound.books, bound.regexes)))
  const codes = bound.issues?.filter(code => /^[a-z][a-z0-9_-]*$/i.test(code))
  if (codes?.length) item.append(el("p", "problem", tr("问题码 · {0}", maskSecrets(codes.join(" · ")))))
}

export function bindingPreview(bindings: BoundPack[]) {
  return bindings.map(bound => {
    const item = el("article", "tavern-binding")
    const version = maskSecrets(bound.packRef.packVersion)
    const state = bound.removed
      ? tr("{0}（已移除）", version)
      : version + " · " + (bound.enabled ? tr("已启用") : tr("已停用"))
    item.append(row(el("strong", "", maskSecrets(bound.name)), el("small", "", state)))
    summary(item, bound)
    const aliases = Object.keys(bound.aliases ?? {}).length
    const imports = Object.keys(bound.castImports ?? {}).length
    if (aliases || imports) item.append(el("small", "muted", tr("别名 {0} · 角色关联 {1}", aliases, imports)))
    return item
  })
}

export function bindingEditor(
  rows: BindingRow[],
  packs: PackVersion[],
  redraw: () => void,
  links: (r: BindingRow, pack?: PackVersion) => void,
) {
  const result = el("div", "tavern-binding-rows")
  const versions = new Map<string, PackVersion[]>()
  for (const pack of packs) {
    const id = pack.ref.installedPackId
    if (!versions.has(id)) versions.set(id, [])
    versions.get(id)!.push(pack)
  }
  const available = [...versions.values()].map(group => group.at(-1)!)
  if (available.length) {
    const select = el("select", "tavern-binding-pick")
    select.setAttribute("aria-label", tr("选择玩法包"))
    for (const pack of available) {
      const title = [pack.name]
      if (pack.externalPackId !== pack.name) title.push(pack.externalPackId)
      title.push(pack.ref.packVersion)
      select.add(new Option(title.map(maskSecrets).join(" · ")))
    }
    const add = button(tr("添加"), undefined, "tavern-binding-add")
    add.onclick = () => {
      rows.push(bindingRow(available[select.selectedIndex].ref))
      redraw()
    }
    result.append(row(select, add))
  } else result.append(el("p", "", tr("请先在「玩法包」中导入可用版本。")))
  const sortable = rows.filter(r => r.saved && !r.removed)

  function entry(r: BindingRow) {
    const item = el("article", "tavern-binding")
    const group = versions.get(r.ref.installedPackId) ?? []
    const index = group.findIndex(pack => pack.ref.packVersion === r.ref.packVersion)
    const same = r.saved?.packRef.packVersion === r.ref.packVersion
    const unavailable = index < 0 || (same && r.saved?.unavailable)
    const name = group[index]?.name ?? r.saved!.name
    const picker = el("select", "tavern-binding-version")
    picker.setAttribute("aria-label", tr("版本"))
    for (const version of group) picker.add(new Option(maskSecrets(version.ref.packVersion)))
    if (index < 0) {
      const missing = new Option(maskSecrets(r.ref.packVersion))
      missing.disabled = true
      picker.add(missing)
    }
    picker.selectedIndex = index < 0 ? group.length : index
    picker.disabled = picker.length <= 1
    picker.onchange = () => {
      r.ref = group[picker.selectedIndex].ref
      redraw()
    }
    const heading = row(el("strong", "", maskSecrets(name)), picker)
    if (r.saved) heading.append(el("small", "muted", bindingTag(r.id)))
    if (!r.removed && !unavailable) heading.append(el("small", "muted", r.enabled ? tr("已启用") : tr("已停用")))
    item.append(heading)
    if (
      same &&
      r.saved &&
      r.saved.enabled === r.enabled &&
      r.saved.removed === r.removed &&
      !aliasesChanged(r) &&
      !castChanged(r)
    )
      summary(item, r.saved)
    else item.append(el("p", "", tr("未保存，预览可查看资源数量。")))
    const actions = row()
    if (!r.removed) {
      const toggle = button(r.enabled ? tr("停用") : tr("启用"), undefined, "tavern-binding-toggle")
      toggle.disabled = !r.enabled && !!unavailable
      toggle.onclick = () => {
        r.enabled = !r.enabled
        redraw()
      }
      actions.append(toggle)
      if (r.saved && sortable.length > 1) {
        for (const delta of [-1, 1]) {
          const move = delta < 0 ? iconButton(tr("上移"), ArrowUp) : iconButton(tr("下移"), ArrowDown)
          const other = sortable[sortable.indexOf(r) + delta]
          move.disabled = !other
          move.onclick = () => {
            const i = rows.indexOf(r)
            const j = rows.indexOf(other)
            rows[i] = other
            rows[j] = r
            redraw()
          }
          actions.append(move)
        }
      }
      if (r.saved && !unavailable) {
        const reset = button(r.reset ? tr("取消重置") : tr("重置一次性记录"), undefined, "tavern-binding-reset")
        reset.onclick = () => {
          r.reset = !r.reset
          redraw()
        }
        actions.append(reset)
      }
    }
    const remove = button(r.removed ? tr("恢复") : tr("移除"), undefined, r.removed ? "" : "danger")
    remove.disabled = r.removed && !!unavailable
    remove.onclick = () => {
      if (!r.saved) rows.splice(rows.indexOf(r), 1)
      else {
        r.removed = !r.removed
        r.enabled = !r.removed
        r.reset = false
      }
      redraw()
    }
    actions.append(remove)
    if (!r.removed || r.aliases.size || r.castImports.size) {
      const edit = button(
        tr("别名 {0} · 角色关联 {1}", r.aliases.size, r.castImports.size),
        undefined,
        "tavern-binding-links",
      )
      edit.onclick = () => links(r, group[index])
      actions.append(edit)
    }
    item.append(actions)
    return item
  }

  if (!rows.length && available.length) result.append(el("p", "", tr("此范围还没有绑定玩法包。")))
  for (const r of rows) if (!r.removed) result.append(entry(r))
  const removed = rows.filter(r => r.removed)
  if (removed.length) {
    result.append(el("h3", "", tr("已移除的绑定")))
    for (const r of removed) result.append(entry(r))
  }
  return result
}
