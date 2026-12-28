import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { PackScopeView, PackVersion } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { field, row } from "./common"
import type { BindingRow } from "./tavernBindingsDraft"
import { bindingTag } from "./tavernBindingsRows"
import { packCast, type CastShelf } from "./tavernPackCast"

type Targets = NonNullable<PackScopeView["targets"]>
type Actions = {
  dialog: HTMLDialogElement
  updateShelf: CastShelf
  changed: () => void
  run: (task: () => Promise<string | void>) => void
}

function aliasEditor(aliases: BindingRow["aliases"], targets: Targets, changed: () => void) {
  const section = el("section", "tavern-binding-aliases")
  const labels = targets.map(({ bindingId, name, scope }) => {
    const kind =
      scope.kind === "chat" ? tr("对话玩法包") : scope.kind === "character" ? tr("角色玩法包") : tr("全局玩法包")
    return [kind, maskSecrets(name), bindingTag(bindingId)].join(" · ")
  })
  function draw(editing?: string) {
    const title = row(el("h3", "", tr("绑定别名")))
    section.replaceChildren(title)
    if (aliases.size) {
      const clear = button(tr("清空别名"), undefined, "tavern-binding-alias-clear")
      clear.onclick = () => {
        aliases.clear()
        changed()
        draw()
      }
      title.append(clear)
    }
    for (const [name, id] of aliases) {
      const edit = button(tr("编辑"), undefined, "tavern-binding-alias-edit")
      edit.disabled = !targets.length
      edit.onclick = () => draw(name)
      const remove = button(tr("移除"), undefined, "tavern-binding-alias-remove")
      remove.onclick = () => {
        aliases.delete(name)
        changed()
        draw()
      }
      const target = labels[targets.findIndex(t => t.bindingId === id)] ?? tr("原目标不可用")
      section.append(row(el("strong", "", maskSecrets(name) + " → " + target), edit, remove))
    }
    if (!targets.length) {
      section.append(el("p", "muted", tr("请先保存目标绑定，再为它设置别名。")))
      return
    }
    const name = field(tr("别名"))
    name.className = "tavern-binding-alias-name"
    if (editing !== undefined && maskSecrets(editing) === editing) name.value = editing
    const target = el("select", "tavern-binding-alias-target")
    target.setAttribute("aria-label", tr("目标绑定"))
    target.add(new Option(tr("目标绑定")))
    for (const label of labels) target.add(new Option(label))
    if (editing !== undefined) target.selectedIndex = 1 + targets.findIndex(t => t.bindingId === aliases.get(editing))
    const apply = button(editing === undefined ? tr("添加别名") : tr("确定"), undefined, "tavern-binding-alias-apply")
    const error = el("p", "problem")
    error.setAttribute("role", "alert")
    apply.onclick = () => {
      const key = name.value
      const selected = targets[target.selectedIndex - 1]
      if (!selected || !key || key === "self" || key === "card" || (key !== editing && aliases.has(key))) {
        error.textContent = tr("请选择目标，并填写不重复的别名。self 和 card 是保留名称。")
        return
      }
      if (maskSecrets(key) !== key) {
        error.textContent = tr("可能包含私密信息，请修改后再提交。")
        return
      }
      if (editing !== undefined) aliases.delete(editing)
      aliases.set(key, selected.bindingId)
      changed()
      draw()
    }
    const fields = row(name, target, apply)
    if (editing !== undefined) {
      const cancel = button(tr("取消"))
      cancel.onclick = () => draw()
      fields.append(cancel)
    }
    section.append(fields, error)
  }
  draw()
  return section
}

export function bindingLinks(r: BindingRow, pack: PackVersion | undefined, targets: Targets, actions: Actions) {
  const panel = el("div", "tavern-binding-links-panel")
  const title = [pack?.name ?? r.saved!.name, r.ref.packVersion].map(maskSecrets)
  if (r.saved) title.push(bindingTag(r.id))
  const imports = r.castImports
  const group = el("section", "tavern-binding-cast")
  const members = pack?.cast ?? []
  const cards = pack?.resources?.filter(source => source.kind === "castCard") ?? []

  function refresh() {
    actions.changed()
    draw()
  }

  function draw() {
    const heading = row(el("h3", "", tr("角色关联")))
    group.replaceChildren(heading)
    if (imports.size) {
      const clear = button(tr("清空关联"), undefined, "tavern-binding-cast-clear")
      clear.onclick = () => {
        imports.clear()
        refresh()
      }
      heading.append(clear)
    }
    for (const [key, ref] of imports) {
      const unlink = button(tr("解除关联"), undefined, "tavern-binding-unlink")
      unlink.onclick = () => {
        imports.delete(key)
        refresh()
      }
      const inspect = button(tr("查看角色"), undefined, "tavern-binding-inspect")
      const label = el("strong", "", maskSecrets(key))
      inspect.onclick = () =>
        actions.run(async () => {
          const entry = await service.TavernReadPackCast(ref.domainId, ref.operationId)
          if (!entry) throw new Error("tavern/pack-cast-missing")
          if (
            entry.domainId !== ref.domainId ||
            entry.operationId !== ref.operationId ||
            entry.ref.installedPackId !== r.ref.installedPackId ||
            entry.localCastId !== key
          )
            throw new Error("tavern/pack-cast-mismatch")
          if (entry.historyPending) throw new Error("tavern/pack-cast-pending")
          if (!actions.dialog.open) return
          const shelf = await service.TavernShelf()
          const character = shelf?.find(item => item.card.id === entry.characterId)
          if (!character) return tr("暂时无法在角色架核对新角色，请刷新角色架。")
          const kind = entry.fromManifest ? tr("清单角色") : tr("角色卡")
          label.textContent = [key, character.card.name, kind, entry.ref.packVersion].map(maskSecrets).join(" · ")
        })
      group.append(row(label, inspect, unlink))
    }
    for (const member of members) {
      group.append(source(member.localId, member.name, true))
    }
    for (const card of cards) group.append(source(card.localId, card.localId, false))
  }

  function source(id: string, name: string, member: boolean) {
    const kind = member ? tr("清单角色") : tr("角色卡")
    const label = [kind, name, ...(name === id ? [] : [id])].map(maskSecrets).join(" · ")
    const cast = packCast(pack!, id, member, { id: r.id, previous: imports.get(id) })
    const create = button(cast.label, undefined, member ? "tavern-binding-member-create" : "tavern-binding-card-create")
    const adopt = () =>
      actions.run(async () => {
        try {
          return await cast.create(actions.dialog, actions.updateShelf, ref => {
            imports.set(id, ref)
            actions.changed()
          })
        } finally {
          if (actions.dialog.open) draw()
        }
      })
    create.onclick = () => {
      if (cast.confirmed) return adopt()
      const cancel = button(tr("取消"))
      cancel.onclick = draw
      const prompt = cast.retry ? tr("确认继续并关联") : tr("确认创建并关联")
      const confirm = button(prompt, undefined, "primary tavern-binding-cast-confirm")
      confirm.onclick = () => {
        if (group.contains(confirm)) adopt()
      }
      group.replaceChildren(el("strong", "", label), el("p", "", cast.note))
      if (imports.has(id)) group.append(el("p", "", tr("将替换此编号的角色关联，原角色仍会保留。")))
      const note = cast.retry
        ? tr("核对后会关联到当前绑定。关联需另行保存，放弃更改不会删除角色。")
        : tr("角色会立即创建。关联需另行保存，放弃更改不会删除角色。")
      group.append(el("p", "", note), row(cancel, confirm))
      cancel.focus()
    }
    return row(el("strong", "", label), create)
  }

  panel.append(
    el("strong", "", title.join(" · ")),
    el("p", "muted", tr("别名指向已保存的绑定。返回编辑后保存更改。")),
    aliasEditor(r.aliases, targets, actions.changed),
  )
  if (members.length || cards.length || imports.size) {
    panel.append(group)
    draw()
  }
  return panel
}
