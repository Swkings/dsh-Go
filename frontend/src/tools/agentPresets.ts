import {
  ReadAgentPreset,
  ReadAgentPresets,
  SetDefaultAgentPreset,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { AgentPreset, AgentPresets } from "../../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import { api } from "../api"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, modal } from "../ui"
import { card, row } from "./common"
import { presetAuthor, type CreatorContext } from "./presetAuthor"

const issues = translatedLabels({
  "profile/read-only": "只读",
  "settings/conflict": "主机上的设置已变更，请刷新后重新核对。",
  "settings/rejected": "主机拒绝了更改",
  "settings/unknown": "主机未确认操作结果。请刷新核对，不要重复提交。",
  "settings/unverified": "已写入，未能核对。请检查主机设置。",
})

export function mountAgentPresets(root: HTMLElement, host: string, ctx?: CreatorContext) {
  const refresh = button(tr("刷新"), undefined, "agent-presets-refresh")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  const list = el("div", "tool-grid agent-presets")
  const create = button(tr("新建 Agent 预设"), undefined, "agent-preset-new")
  create.hidden = true
  const controls = row(el("h2", "", tr("Agent 预设")), refresh, create)
  root.append(controls, status, problem, list)
  let closed = false
  let connection: string | undefined
  let active: HTMLDialogElement | undefined
  const hint = tr("默认预设仅用于这台主机上的新对话。")
  const name = (preset: AgentPreset) => preset.name || preset.id

  async function run(job: (connection: string) => Promise<void>, write = false) {
    if (closed || refresh.disabled || active?.open) return
    list.inert = refresh.disabled = true
    problem.textContent = ""
    status.textContent = write ? tr("正在处理…") : tr("正在读取…")
    try {
      const key = await api.promptConnection()
      if (closed) return
      if (connection !== undefined && connection !== key) throw new Error("dsh/disconnected")
      connection = key
      await job(key)
    } catch (e) {
      if (closed) return
      const code = e instanceof Error ? e.message : String(e)
      status.textContent = ""
      create.hidden = true
      list.replaceChildren()
      controls.querySelector(".agent-presets-reset")?.remove()
      problem.textContent =
        issues[code] ??
        (code === "dsh/disconnected"
          ? tr("主机连接已变更，请重新打开预设。")
          : write
            ? tr("主机未确认操作结果。请刷新核对，不要重复提交。")
            : tr("无法读取主机设置。"))
    } finally {
      list.inert = refresh.disabled = false
    }
  }
  function show(doc: AgentPreset) {
    void run(async key => {
      const content = await ReadAgentPreset(key, doc.id)
      if (closed) return
      const d = (active = modal(name(doc)))
      d.classList.add("agent-preset-content")
      d.append(el("pre", "", maskSecrets(content)))
      status.textContent = hint
      d.showModal()
    })
  }
  function choose(current: AgentPresets, preset?: AgentPreset) {
    if (closed || refresh.disabled || active?.open) return
    const title = preset ? tr("设为新对话默认预设") : tr("恢复主机默认预设")
    const d = (active = modal(title))
    d.classList.add("agent-preset-confirm")
    const cancel = button(tr("取消"))
    const confirm = button(tr("确定"), undefined, "primary")
    d.append(el("strong", "", maskSecrets(host)))
    if (preset) d.append(el("p", "", name(preset)), el("code", "", preset.id))
    d.append(el("p", "", hint), row(cancel, confirm))
    cancel.onclick = () => d.close()
    confirm.onclick = () => {
      if (!d.open) return
      d.close()
      void run(
        async key => render(await SetDefaultAgentPreset(key, current.revision, preset?.id ?? "", !preset), true),
        true,
      )
    }
    d.showModal()
  }
  function render(snapshot: AgentPresets, saved = false) {
    if (closed) return
    list.replaceChildren()
    controls.querySelector(".agent-presets-reset")?.remove()
    if (snapshot.writable && snapshot.custom) {
      const reset = button(tr("恢复主机默认预设"), undefined, "agent-presets-reset")
      reset.onclick = () => choose(snapshot)
      controls.append(reset)
    }
    status.textContent = saved ? tr("已核对主机上的默认预设。") : snapshot.writable ? hint : tr("只读")
    const presets = snapshot.presets ?? []
    const creator = ctx && presets.some(p => p.id === "cordis" && !p.broken)
    function author(source?: AgentPreset, edit = false) {
      if (!ctx || !connection || !creator || closed || active?.open || refresh.disabled) return
      active = presetAuthor(ctx, host, connection, presets, source, edit)
    }
    create.hidden = !creator
    create.onclick = () => author()
    for (const preset of presets) {
      const item = card(name(preset) + (preset.isDefault ? tr(" · 默认") : ""), preset.description)
      item.dataset.preset = preset.id
      if (name(preset) !== preset.id) item.append(el("code", "", preset.id))
      if (preset.broken) item.append(el("p", "problem", tr("此预设无法加载。")))
      else {
        const view = button(tr("查看预设"))
        view.onclick = () => show(preset)
        const actions = row(view)
        if (snapshot.writable && !preset.isDefault && !preset.internal) {
          const change = button(tr("设为新对话默认预设"), undefined, "agent-preset-set")
          change.onclick = () => choose(snapshot, preset)
          actions.append(change)
        }
        if (creator && !preset.internal) {
          const copy = button(tr("复制为新预设"), undefined, "agent-preset-copy")
          copy.onclick = () => author(preset)
          actions.append(copy)
          if (preset.editable) {
            const edit = button(tr("编辑"), undefined, "agent-preset-edit")
            edit.onclick = () => author(preset, true)
            actions.append(edit)
          }
        }
        item.append(actions)
      }
      list.append(item)
    }
  }
  refresh.onclick = () => void run(async key => render(await ReadAgentPresets(key)))
  refresh.click()
  return () => {
    closed = true
    active?.close()
  }
}
