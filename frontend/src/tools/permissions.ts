import type {
  PermissionDefaults,
  PermissionPreset,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import { api } from "../api"
import { tr, translatedLabels } from "../i18n"
import { permissionHint } from "../newChatOptions"
import { maskSecrets } from "../privacy"
import { button, el, modal } from "../ui"
import { row } from "./common"

const names = translatedLabels({
  "read-only": "只读",
  "workspace-write": "工作区内修改",
  "danger-full-access": "完全权限",
  auto: "自动审查",
})

const errors = translatedLabels({
  "dsh/disconnected": "连接已更换，请重新打开「模型与权限」。",
  "dsh/chat-permission-failed": "主机未确认权限",
  "profile/unavailable": "无法读取主机设置。",
  "profile/read-only": "只读",
  "settings/conflict": "主机上的设置已变更，请刷新后重新核对。",
  "settings/rejected": "主机拒绝了更改",
  "settings/unknown": "主机未确认操作结果。请刷新核对，不要重复提交。",
  "settings/unverified": "已写入，未能核对。请检查主机设置。",
})

function label({ value, name }: PermissionPreset) {
  return names[value] ?? maskSecrets(name && name !== value ? name + " · " + value : value)
}

function hint(preset: PermissionPreset) {
  return permissionHint(names[preset.value] ? { value: preset.value } : preset)
}

export function mountPermissions(section: HTMLElement, host: string, session: () => HTMLSelectElement | undefined) {
  const refresh = button(tr("刷新"))
  const list = el("div", "tool-list")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  section.replaceChildren(row(el("h3", "", tr("权限预设")), refresh), list, status)
  let closed = false
  let connection: string | undefined
  let popup: HTMLDialogElement | undefined

  async function run(write?: (connection: string) => Promise<PermissionDefaults | void>) {
    if (closed || refresh.disabled || popup?.open) return
    refresh.disabled = list.inert = true
    status.className = "muted"
    status.textContent = write ? tr("正在处理…") : tr("正在读取权限…")
    try {
      const owner = await api.promptConnection()
      if (closed) return
      if (connection !== undefined && connection !== owner) throw new Error("dsh/disconnected")
      connection = owner
      const state = write ? await write(owner) : await api.readPermissionDefaults(owner)
      if (closed) return
      if (state) render(state)
      status.textContent = write ? (state ? tr("写入后已核对") : tr("已应用预设")) : ""
    } catch (e) {
      if (closed) return
      const code = e instanceof Error ? e.message : String(e)
      list.replaceChildren()
      status.className = "problem"
      status.textContent = errors[code] ?? (write ? errors["settings/unknown"] : tr("无法读取主机设置。"))
    } finally {
      refresh.disabled = list.inert = false
    }
  }

  function confirm(state: PermissionDefaults, preset?: PermissionPreset, target?: HTMLSelectElement) {
    if (closed || refresh.disabled || popup?.open) return
    const value = preset?.value ?? ""
    const title = target ? tr("更改当前会话权限？") : preset ? tr("更改新会话默认权限？") : tr("恢复默认值")
    const d = (popup = modal(title))
    const id = target?.value
    const content = el("div", "tool-list")
    if (host) content.append(el("strong", "", maskSecrets(host)))
    if (target) content.append(el("p", "", maskSecrets(target.selectedOptions[0].text)))
    else content.append(el("p", "", tr("只影响这台主机上以后创建的会话。现有会话的权限不变。")))
    if (preset) content.append(el("strong", "", label(preset)), el("p", "", hint(preset)))
    else content.append(el("p", "", tr("移除无效的默认权限，改用主机的默认设置。")))
    const risky = value !== "workspace-write" && value !== "read-only"
    const save = button(tr("确定"), undefined, risky ? "danger" : "primary")
    if (risky) {
      if (value === "danger-full-access")
        content.append(el("p", "problem", tr("模型可访问工作区外的文件并直接执行命令，可能导致数据丢失。")))
      if (value === "auto") content.append(el("p", "problem", tr("模型可能误判操作风险。")))
      const acknowledgement = el("label", "setup-ack")
      const check = el("input")
      check.type = "checkbox"
      save.disabled = true
      check.onchange = () => (save.disabled = !check.checked)
      acknowledgement.append(check, preset ? tr("我确认使用「{0}」权限", label(preset)) : tr("我已核对以上内容"))
      content.append(acknowledgement)
    }
    const cancel = button(tr("取消"))
    cancel.onclick = () => d.close()
    save.onclick = () => {
      if (closed || !d.open || save.disabled) return
      d.close()
      void run(async owner => {
        if (target) {
          if (!id || session()?.value !== id) throw new Error("dsh/chat-permission-failed")
          return api.applyChatOption(owner, id, { permission: value })
        }
        const next = await api.setPermissionDefault(owner, state.revision, value, !preset)
        if (
          !next?.defaultPreset ||
          next.invalidDefault ||
          !(next.revision > state.revision) ||
          (preset ? next.defaultPreset !== value : next.defaultPreset === "auto")
        )
          throw new Error("settings/unverified")
        return next
      })
    }
    content.append(row(cancel, save))
    d.append(content)
    d.showModal()
  }

  function render(state: PermissionDefaults) {
    list.replaceChildren()
    if (state.invalidDefault) {
      list.append(el("p", "problem", tr("自动审查仅适用于单个会话。请恢复默认值后再选择权限。")))
      if (state.writable) {
        const reset = button(tr("恢复默认值"))
        reset.onclick = () => confirm(state)
        list.append(row(reset))
      } else list.append(el("small", "muted", tr("只读")))
      return
    }

    function choices(presets: PermissionPreset[], defaults: boolean) {
      const title = defaults ? tr("新会话默认权限") : tr("选择权限预设")
      const select = el("select")
      select.setAttribute("aria-label", title)
      select.add(new Option(title, ""))
      for (const item of presets) select.add(new Option(label(item), item.value))
      const save = button(defaults ? tr("设为默认") : tr("更改权限"))
      const detail = el("small", "muted")
      const current = () => presets.find(p => p.value === select.value)
      function update() {
        const item = current()
        detail.textContent = item ? hint(item) : ""
        save.disabled = !item || (defaults && item.value === state.defaultPreset)
      }
      select.onchange = update
      save.onclick = () => {
        const preset = current()
        if (!preset) return
        const target = defaults ? undefined : session()
        if (!defaults && !target?.value) {
          status.textContent = tr("请选择会话和权限")
          return
        }
        confirm(state, preset, target)
      }
      update()
      list.append(row(select, save), detail)
    }

    const options = state.options ?? []
    const preset = options.find(option => option.value === state.defaultPreset)
    const effective = preset ? label(preset) : maskSecrets(state.defaultPreset)
    list.append(el("strong", "", tr("主机默认值 · {0}", effective)))
    if (!state.writable) list.append(el("small", "muted", tr("只读")))
    else if (!state.defaultOptions?.length) list.append(el("small", "muted", tr("主机未提供可选的默认权限。")))
    else choices(state.defaultOptions, true)
    if (options.length) choices(options, false)
  }

  refresh.onclick = () => void run()
  void run()
  return () => {
    closed = true
    popup?.close()
  }
}
