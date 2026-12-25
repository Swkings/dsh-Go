import { ArrowDown, ArrowUp, X } from "lucide"
import type {
  Character,
  Group,
  GroupMember,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr, translatedLabels } from "../i18n"
import { el, iconButton } from "../ui"
import { action, field, row } from "./common"
import { tavernError } from "./tavernError"
import "./tavernGroup.css"

const modes = translatedLabels({
  natural: "自然",
  listOrder: "按名单顺序",
  randomPool: "随机池",
  manual: "手动点名",
  director: "导演选角",
})

function labeled(name: string, control: HTMLElement) {
  const label = el("label", "tool-row")
  label.append(name, control)
  return label
}

function toggle(name: string, value: boolean, onChange: (value: boolean) => void) {
  const input = field(name, "checkbox")
  input.checked = value
  input.onchange = () => onChange(input.checked)
  const label = el("label", "tool-row")
  label.append(input, name)
  return label
}

export function editGroup(
  dialog: HTMLDialogElement,
  host: Character,
  shelf: Character[],
  group: Group | undefined,
  save: (next: Group, greetings: boolean) => Promise<void>,
) {
  const names = new Map(shelf.map(c => [c.card.id, c.card.name]))
  function member(characterId: string): GroupMember {
    return {
      characterId,
      muted: false,
      modelRole: characterId === host.card.id ? "main" : "helper",
      talkativeness: shelf.find(c => c.card.id === characterId)!.card.talkativeness,
    }
  }
  const members = group ? (group.members ?? []).map(m => ({ ...m })) : [member(host.card.id)]
  const title = field(tr("群名"), "text", group?.title ?? host.card.name)
  const activation = el("select")
  for (const [id, name] of Object.entries(modes)) activation.add(new Option(name, id))
  activation.value = group?.activation ?? "natural"
  const casting = el(
    "p",
    "muted",
    tr("按已有导演建议安排发言，每条建议只用一次。没有可用建议时，请先运行导演或手动点名。"),
  )
  casting.hidden = activation.value !== "director"
  activation.onchange = () => (casting.hidden = activation.value !== "director")
  const limit = field(tr("每轮最多发言人数"), "number", String(group?.maxSpeakersPerTurn ?? 3))
  limit.min = "1"
  limit.required = true
  let self = group?.allowSelfResponses ?? false
  let greetings = true
  const list = el("div", "tool-list")
  const available = el("select")
  available.setAttribute("aria-label", tr("选择角色"))
  const add = action(tr("添加成员"), () => {
    members.push(member(available.value))
    render()
  })
  const picker = row(available, add)

  function render() {
    list.replaceChildren()
    available.replaceChildren()
    for (const [id, name] of names)
      if (!members.some(m => m.characterId === id)) available.add(new Option(name, id))
    picker.hidden = !available.length
    members.forEach((m, index) => {
      const name = names.get(m.characterId) ?? m.characterId + " · " + tr("不可用")
      const up = iconButton(tr("上移 {0}", name), ArrowUp)
      const down = iconButton(tr("下移 {0}", name), ArrowDown)
      const remove = iconButton(tr("移除 {0}", name), X)
      up.disabled = index === 0
      down.disabled = index === members.length - 1
      function move(to: number) {
        members.splice(index, 1)
        members.splice(to, 0, m)
        render()
      }
      up.onclick = () => move(index - 1)
      down.onclick = () => move(index + 1)
      remove.onclick = () => {
        members.splice(index, 1)
        render()
      }
      const model = el("select")
      model.setAttribute("aria-label", tr("{0} 的模型", name))
      model.add(new Option(tr("主模型"), "main"))
      model.add(new Option(tr("辅助模型"), "helper"))
      model.value = m.modelRole
      model.onchange = () => (m.modelRole = model.value)
      const talk = field(tr("{0} 的话量", name), "range", String(m.talkativeness * 100))
      const value = el("output", "", Math.round(m.talkativeness * 100) + "%")
      talk.oninput = () => {
        m.talkativeness = talk.valueAsNumber / 100
        value.textContent = talk.value + "%"
      }
      const item = el("section", "tavern-member")
      item.append(
        row(el("strong", "", name), up, down, remove),
        row(
          toggle(tr("成员静音"), m.muted, on => (m.muted = on)),
          model,
        ),
        row(el("span", "", tr("话量")), talk, value),
      )
      list.append(item)
    })
  }

  const error = el("p", "problem")
  const submit = action(
    group ? tr("保存") : tr("新建群聊"),
    async () => {
      if (!title.value.trim()) {
        error.textContent = tr("请输入群名。")
        title.focus()
        return
      }
      if (!activation.value) {
        error.textContent = tr("请选择轮流方式。")
        activation.focus()
        return
      }
      if (!limit.reportValidity()) return
      dialog.inert = true
      try {
        await save(
          {
            title: title.value,
            activation: activation.value,
            maxSpeakersPerTurn: limit.valueAsNumber,
            allowSelfResponses: self,
            members,
          },
          greetings,
        )
        dialog.close()
      } catch (e) {
        error.textContent = tavernError(e)
        dialog.inert = false
      }
    },
    "primary",
  )
  dialog.oncancel = event => {
    if (dialog.inert) event.preventDefault()
  }
  dialog.classList.add("tavern-group")
  dialog.append(
    el("p", "muted", tr("主持角色为「{0}」。移出名单后仍由该角色保存群聊。", host.card.name)),
    labeled(tr("群名"), title),
    labeled(tr("轮流方式"), activation),
    casting,
    labeled(tr("每轮最多发言人数"), limit),
    toggle(tr("允许角色接着自己说"), self, on => (self = on)),
  )
  if (!group) dialog.append(toggle(tr("加入成员开场白"), greetings, on => (greetings = on)))
  dialog.append(
    el("strong", "", tr("发言名单")),
    el("p", "muted", tr("自然模式下，话量越高越容易发言。静音成员仍可被点名。")),
    list,
    picker,
    error,
    row(submit),
  )
  render()
  dialog.showModal()
}

export function groupSpeakers(select: HTMLSelectElement, group: Group, shelf: Character[]) {
  const names = new Map(shelf.map(c => [c.card.id, c.card.name]))
  select.replaceChildren(new Option(tr("本轮不点名 · {0}", modes[group.activation] ?? tr("请选择轮流方式。")), ""))
  for (const m of group.members ?? []) {
    const name = names.get(m.characterId) ?? m.characterId + " · " + tr("不可用")
    const option = new Option(m.muted ? name + " · " + tr("已静音") : name, m.characterId)
    option.disabled = !names.has(m.characterId)
    select.add(option)
  }
}
