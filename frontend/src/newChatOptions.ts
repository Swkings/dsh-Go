import { SlidersHorizontal } from "lucide"
import { rpc, type ChatSetup } from "./api"
import type { Draft } from "./composer"
import { tr } from "./i18n"
import { maskSecrets } from "./privacy"
import { button, el, modal, setIconTitle } from "./ui"
import "./newChatOptions.css"

interface Preset {
  id: string
  name?: string
  description?: string
  isDefault?: boolean
  broken?: string
}
interface Permission {
  value: string
  name?: string
  description?: string
}
interface Permissions {
  options: Permission[]
  defaultPreset: string
}
interface Effort {
  id: string
  name?: string
}
interface Models {
  default?: { provider: string; model: string }
  groups: {
    id: string
    name?: string
    models: { id: string; name?: string; reasoning?: { efforts?: Effort[] } }[]
  }[]
}
const hidden = new Set(["dsh-go-companion-full", "dsh-go-diagnostics"])

export function permissionHint(permission: Permission) {
  if (permission.description?.trim()) return maskSecrets(permission.description)
  switch (permission.value) {
    case "read-only":
      return tr("只查看文件，不做修改。")
    case "workspace-write":
      return tr("可修改工作区内的文件，超出范围时会先询问。")
    case "danger-full-access":
      return tr("允许直接执行命令，不再逐次询问。")
    case "auto":
      return tr("由模型逐次审查，拿不准时再询问。")
    default:
      return tr("主机未提供权限说明。请先核实此预设的授权范围。")
  }
}

function field(form: HTMLElement, name: string, title: string) {
  const row = el("label")
  const select = el("select")
  select.name = name
  select.setAttribute("aria-label", title)
  row.append(el("span", "", title), select)
  form.append(row)
  return select
}

function option(select: HTMLSelectElement, label: string, value: string, disabled = false) {
  const entry = new Option(maskSecrets(label), value)
  entry.disabled = disabled
  select.add(entry)
}

interface Editing {
  panel: HTMLElement
  choices: ChatSetup
  created: boolean
  confirmed: boolean
  refresh(): void
}

function select(field: HTMLSelectElement, value: string, label = value) {
  field.value = value
  if (field.selectedIndex < 0) {
    // Keep an unavailable pending choice visible until the user replaces or discards it.
    option(field, label + " · " + tr("不可用"), value, true)
    field.value = value
  }
}

function presetPicker({ panel, choices }: Editing, presets: Preset[]) {
  const available = presets.filter(p => !hidden.has(p.id))
  const usable = available.filter(p => p.broken == null)
  const fallback = usable.find(p => p.isDefault) ?? usable[0] ?? available[0]
  if (!fallback) {
    delete choices.preset
    return
  }
  const preset = field(panel, "preset", tr("Agent 预设"))
  for (const item of available) {
    const note = item.broken != null ? " · " + tr("不可用") : item === fallback ? tr(" · 默认") : ""
    option(preset, (item.name || item.id) + note, item.id, item.broken != null)
  }
  preset.value = available.find(p => p.id === choices.preset && p.broken == null)?.id ?? fallback.id
  preset.disabled = available.length === 1
  const detail = el("small")
  panel.append(detail)
  const describe = () => {
    const item = available[preset.selectedIndex]
    detail.textContent = maskSecrets(item.description || "")
    // A hidden or removed Host default must be overridden at creation.
    if (item.isDefault || item.broken != null) delete choices.preset
    else choices.preset = item.id
  }
  preset.onchange = describe
  describe()
}

function unchanged(created: boolean, value?: string) {
  if (created) return tr("保持当前设置")
  return value ? tr("主机默认值 · {0}", value) : tr("默认")
}

function permissionPicker(edit: Editing, catalog: Permissions | null) {
  const { panel, created, choices } = edit
  const modes = catalog?.options ?? []
  const permission = field(panel, "permission", tr("权限预设"))
  const fallback = modes.find(p => p.value === catalog?.defaultPreset)
  option(permission, unchanged(created, fallback?.name || catalog?.defaultPreset), "")
  for (const mode of modes)
    if (created || mode !== fallback) option(permission, mode.name || mode.value, mode.value)
  if (!created && catalog && !modes.some(p => p.value === choices.permission && p !== fallback))
    delete choices.permission
  select(permission, choices.permission || "")
  permission.disabled = !modes.length && !choices.permission

  const hint = el("small")
  const check = el("input")
  check.type = "checkbox"
  check.checked = edit.confirmed
  const acknowledgement = el("label", "setup-ack")
  const text = el("span")
  acknowledgement.append(check, text)
  panel.append(hint, acknowledgement)
  const explain = () => {
    const mode = choices.permission
      ? modes.find(p => p.value === choices.permission)
      : created
        ? undefined
        : fallback
    hint.textContent = mode ? permissionHint(mode) : ""
    acknowledgement.hidden = !mode || !choices.permission
    text.textContent = mode ? tr("我确认使用「{0}」权限", maskSecrets(mode.name || mode.value)) : ""
  }
  permission.onchange = () => {
    if (permission.value) choices.permission = permission.value
    else delete choices.permission
    check.checked = edit.confirmed = false
    explain()
    edit.refresh()
  }
  check.onchange = () => {
    edit.confirmed = check.checked
    edit.refresh()
  }
  explain()
}

function modelPicker(edit: Editing, catalog: Models | null) {
  const { panel, choices, created } = edit
  const routes =
    catalog?.groups?.flatMap(g => g.models.map(model => ({ provider: g.id, group: g.name || g.id, model }))) ?? []
  if (catalog && !routes.length) panel.append(el("small", "", tr("主机没有可用模型，请先配置服务商凭据。")))
  const model = field(panel, "model", tr("模型"))
  const preferred = catalog?.default
  option(model, unchanged(created, preferred && preferred.provider + " / " + preferred.model), "")
  routes.forEach((r, i) => option(model, r.group + " · " + (r.model.name || r.model.id), String(i)))
  const index = routes.findIndex(r => r.provider === choices.provider && r.model.id === choices.model)
  select(model, choices.model ? String(index) : "", choices.model)
  model.disabled = !routes.length && !choices.model
  const effort = field(panel, "reasoningEffort", tr("推理强度"))
  const selected = () => (model.value ? routes[Number(model.value)] : undefined)
  const efforts = () => {
    const options = selected()?.model.reasoning?.efforts ?? []
    effort.replaceChildren(new Option(tr("默认推理强度"), ""))
    for (const item of options) option(effort, item.name || item.id, item.id)
    select(effort, choices.reasoningEffort || "")
    effort.parentElement!.hidden = !choices.reasoningEffort && !options.length
  }
  model.onchange = () => {
    delete choices.reasoningEffort
    const route = selected()
    if (route) {
      choices.provider = route.provider
      choices.model = route.model.id
    } else {
      delete choices.provider
      delete choices.model
    }
    efforts()
    edit.refresh()
  }
  effort.onchange = () => {
    if (effort.value) choices.reasoningEffort = effort.value
    else delete choices.reasoningEffort
    edit.refresh()
  }
  efforts()
}

export class NewChatOptions {
  readonly root = button("", SlidersHorizontal, "new-chat-options")
  private label = el("span", "truncate")
  private draft?: Draft
  private created = false
  private dialog?: HTMLDialogElement
  private translate?: () => void

  constructor(private changed: (draft: Draft) => void) {
    this.root.hidden = true
    this.root.append(this.label)
    this.root.setAttribute("aria-haspopup", "dialog")
    this.root.onclick = () => void this.open()
  }

  bind(draft: Draft, created: boolean) {
    this.dialog?.close()
    this.draft = draft
    this.created = created
    this.relabel()
  }

  private title() {
    return this.created ? tr("待应用的设置") : tr("新对话选项")
  }

  relabel() {
    const setup = this.draft?.setup
    this.root.hidden = !this.draft || (this.created && !setup)
    const summary = [setup?.preset, setup?.permission, setup?.model, setup?.reasoningEffort].filter(Boolean)
    const label = maskSecrets([this.title(), ...summary].join(" · "))
    this.label.textContent = label
    setIconTitle(this.root, label)
    if (this.dialog?.open) this.translate?.()
  }

  private async open() {
    const draft = this.draft
    if (!draft || this.dialog?.open || this.root.hidden || draft.sending) return
    const created = this.created
    const initial = draft.setup
    const dialog = modal(this.title())
    this.dialog = dialog
    dialog.className = "new-chat-settings"
    const panel = el("div", "setup-fields")
    const cancel = button(tr("取消"))
    const reset = button("", undefined, "setup-reset")
    const save = button(tr("保存"), undefined, "primary")
    save.disabled = true
    const actions = el("div", "actions")
    actions.append(reset, cancel, save)
    dialog.append(panel, actions)
    dialog.addEventListener("close", () => {
      if (this.dialog === dialog) {
        this.dialog = undefined
        this.translate = undefined
      }
    })
    const current = () =>
      this.dialog === dialog &&
      dialog.open &&
      this.root.isConnected &&
      !this.root.closest("[hidden],[inert]") &&
      draft.setup === initial &&
      !draft.sending
    const commit = (value?: ChatSetup) => {
      if (!current()) return
      dialog.close()
      draft.setup = value
      this.relabel()
      this.changed(draft)
    }
    cancel.onclick = () => dialog.close()
    reset.onclick = () => commit()
    let render = () => panel.replaceChildren(el("p", "", tr("正在加载…")))
    this.translate = () => {
      dialog.setAttribute("aria-label", this.title())
      dialog.querySelector("h2")!.textContent = this.title()
      setIconTitle(dialog.querySelector("header button")!, tr("关闭"))
      reset.textContent = created ? tr("放弃待应用的设置") : tr("恢复默认值")
      cancel.textContent = tr("取消")
      save.textContent = tr("保存")
      render()
    }
    this.translate()
    dialog.showModal()

    const [agents, permissions, models] = await Promise.all([
      created ? null : rpc<{ presets: Preset[] }>("agentPresets/list").catch(() => null),
      rpc<Permissions>("permissionPresets/catalog").catch(() => null),
      rpc<Models>("models/catalog").catch(() => null),
    ])
    if (!current()) return
    const problem = el("small", "problem")
    problem.setAttribute("role", "alert")
    const edit: Editing = {
      panel,
      created,
      choices: { ...initial },
      confirmed: false,
      refresh() {
        const unavailable = Array.from(
          panel.querySelectorAll<HTMLSelectElement>("select:not([name=preset])"),
        ).some(field => field.selectedOptions[0]?.disabled)
        problem.textContent = unavailable ? tr("此选项已不可用，请重新选择或放弃设置。") : ""
        save.disabled = unavailable || (!!edit.choices.permission && !edit.confirmed)
      },
    }
    save.onclick = () => {
      if (!save.disabled) commit(Object.values(edit.choices).some(Boolean) ? { ...edit.choices } : undefined)
    }
    render = () => {
      const note = created
        ? tr("修改后请重新发送草稿。放弃设置会保留主机已应用的选项。")
        : tr("首次发送时应用。选择模型也可能更改主机的新会话默认值。")
      panel.replaceChildren(el("small", "", note))
      const failed = (title: string) => panel.append(el("small", "problem", tr("无法读取 {0}", title)))
      if (!created && !agents) failed(tr("Agent 预设"))
      if (!permissions) failed(tr("权限预设"))
      if (!models) failed(tr("模型"))
      if (agents) presetPicker(edit, agents.presets)
      permissionPicker(edit, permissions)
      modelPicker(edit, models)
      panel.append(problem)
      edit.refresh()
    }
    render()
  }
}
