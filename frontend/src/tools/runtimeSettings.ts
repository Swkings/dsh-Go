import { SlidersHorizontal } from "lucide"
import type { RuntimeField } from "../../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import type { RuntimeSettings } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/models"
import {
  ReadRuntimeSettings,
  EditRuntimeSetting,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import type { Tool } from "../shell"
import { button, el, errorText, modal } from "../ui"
import { action, card, row } from "./common"
import { mountSubagentModels } from "./subagentModels"

const labels = translatedLabels({
  maxDepth: "最大递归深度",
  maxActiveSubagents: "同时运行上限",
  maxParallelToolCalls: "每步并行工具调用上限",
  personaPrefix: "人设前缀",
  personaSuffix: "人设后缀",
  enabled: "个性化推荐",
  timeoutMs: "命令超时",
  maxOutputBytes: "输出上限",
  maxTimeoutMs: "最长可申请超时",
  maxSpillBytes: "转存文件上限",
  graceMs: "终止宽限时间",
})
const errors = translatedLabels({
  "dsh/disconnected": "连接已断开",
  "settings/subagent-catalog": "没能读取模型",
  "profile/unavailable": "无法读取主机设置。",
  "profile/read-only": "只读",
  "profile/stale": "主机上的设置已变更，请刷新后重新核对。",
  "settings/conflict": "主机上的设置已变更，请刷新后重新核对。",
  "settings/rejected": "主机拒绝了更改",
  "settings/unknown": "主机未确认操作结果。请刷新核对，不要重复提交。",
  "settings/unverified": "已写入，未能核对。请检查主机设置。",
})

function label(f: RuntimeField) {
  const unit = f.key.endsWith("Ms") ? " (ms)" : f.key.endsWith("Bytes") ? " (B)" : ""
  return labels[f.key] + unit
}

function display(value: unknown) {
  if (typeof value === "boolean") return value ? tr("已启用") : tr("已停用")
  return value === "" ? tr("未设置") : maskSecrets(String(value))
}

function bounds(input: HTMLInputElement, f: RuntimeField) {
  input.min = f.min == null ? "" : String(f.min)
  input.max = f.max == null ? "" : String(f.max)
  input.step = String(f.step ?? "any")
}

function editor(f: RuntimeField) {
  const value = f.value
  if (typeof value === "number") {
    const input = el("input")
    input.type = "number"
    input.required = true
    bounds(input, f)
    input.value = String(value)
    return { input, read: () => input.valueAsNumber }
  }
  if (typeof value === "boolean") {
    const input = el("input")
    input.type = "checkbox"
    input.checked = value
    return { input, read: () => input.checked }
  }
  const input = el("textarea")
  input.rows = 6
  input.spellcheck = false
  input.value = maskSecrets(value) === value ? value : ""
  return { input, read: () => input.value }
}

export const runtimeSettings: Tool = {
  id: "runtime-settings",
  icon: SlidersHorizontal,
  get label() {
    return tr("主机运行参数")
  },
  get group() {
    return tr("配置")
  },
  requiresConnection: true,
  mount(root, ctx) {
    let closed = false
    let models: HTMLElement | undefined
    let popup: HTMLDialogElement | undefined
    const refresh = action(tr("刷新"), load)
    const note = el("p", "muted")
    note.setAttribute("role", "status")
    const list = el("div", "tool-list")
    root.append(row(el("h2", "", this.label), refresh), el("strong", "", ctx.host), note, list)

    function show(snapshot: RuntimeSettings) {
      list.replaceChildren()
      const loop = card(tr("Agent 循环"))
      const shell = card(tr("命令执行"))
      const agents = card(tr("子代理"))
      for (const f of snapshot.fields ?? []) {
        const section = f.namespace === "subagent" ? agents : f.namespace.endsWith("-sandbox") ? shell : loop
        if (!section.parentElement) list.append(section)
        const line = row(el("strong", "", label(f)), el("small", "muted", f.custom ? tr("自定义") : tr("默认")))
        if (typeof f.value === "string" && f.value) {
          const details = el("details", "runtime-prompt")
          details.append(el("summary", "", tr("主机当前值")), el("pre", "", display(f.value)))
          line.append(details)
        } else line.append(el("span", "runtime-value", display(f.value)))
        if (f.writable) {
          const edit = action(tr("编辑"), () => open(snapshot.connection, f))
          edit.setAttribute("aria-label", tr("编辑") + " · " + label(f))
          line.append(edit)
        } else line.append(el("small", "muted", tr("只读")))
        section.append(line)
      }
    }

    async function load() {
      refresh.disabled = true
      models?.remove()
      list.replaceChildren()
      note.textContent = tr("正在读取…")
      try {
        const snapshot = await ReadRuntimeSettings()
        if (closed) return
        note.textContent = ""
        show(snapshot!)
        models = card(tr("子代理模型"))
        root.append(models)
        await mountSubagentModels(models, snapshot!.connection, () => ctx.open("models"), errors)
        if (!closed && !models.parentNode && !list.childElementCount)
          note.textContent = tr("此主机没有可显示的运行参数。")
      } catch (e) {
        note.textContent = errors[errorText(e)] ?? tr("无法读取主机设置。")
      } finally {
        refresh.disabled = false
      }
    }

    function open(connection: string, f: RuntimeField) {
      const d = modal(label(f))
      popup = d
      const { input, read } = editor(f)
      input.setAttribute("aria-label", label(f))
      const save = button(tr("保存修改"), undefined, "primary")
      const reset = button(tr("恢复默认值"))
      reset.hidden = !f.custom
      const problem = el("p", "problem")
      problem.setAttribute("role", "alert")
      const latest = el("div", "runtime-latest")
      const warning = el("p", "muted", tr("原文含疑似敏感信息。要替换整段内容，请重新输入。"))
      const masked = () => typeof f.value === "string" && maskSecrets(f.value) !== f.value
      warning.hidden = !masked()
      function changed() {
        const value = read()
        const sensitive = typeof value === "string" && value !== maskSecrets(value)
        problem.textContent = sensitive ? tr("先移除疑似凭据，再保存人设。") : ""
        save.disabled = sensitive || value === f.value || (masked() && !value) || !input.validity.valid
      }
      const reload = action(tr("重新读取"), async () => {
        try {
          const snapshot = await ReadRuntimeSettings()
          if (closed || !d.open) return
          const field = snapshot?.fields?.find(item => item.namespace === f.namespace && item.key === f.key)
          if (snapshot?.connection !== connection || !field) throw new Error("profile/stale")
          show(snapshot)
          f = field
          if (input instanceof HTMLInputElement && input.type === "number") bounds(input, f)
          warning.hidden = !masked()
          latest.replaceChildren(el("strong", "", tr("主机当前值")), el("pre", "", display(f.value)))
          reload.hidden = true
          if (!f.writable) {
            problem.textContent = tr("只读")
            return
          }
          input.disabled = input.readOnly = reset.disabled = false
          reset.hidden = !f.custom
          save.textContent = tr("核对后保存")
          changed()
          problem.textContent = tr("你的草稿已保留。请核对后再保存。")
        } catch (e) {
          problem.textContent = errors[errorText(e)] ?? tr("无法读取主机设置。")
        }
      })
      reload.hidden = true
      input.oninput = changed
      changed()
      async function submit(unset: boolean) {
        if (!unset && !input.reportValidity()) return
        list.inert = refresh.disabled = true
        input.disabled = save.disabled = reset.disabled = true
        problem.textContent = ""
        try {
          const snapshot = await EditRuntimeSetting(connection, {
            namespace: f.namespace,
            key: f.key,
            revision: f.revision,
            reset: unset,
            value: unset ? null : read(),
          })
          if (closed) return
          d.close()
          show(snapshot!)
          note.textContent = tr("写入后已核对")
        } catch (e) {
          if (closed) return
          const code = errorText(e)
          problem.textContent = errors[code] ?? errors["settings/unknown"]
          if (code === "settings/rejected") {
            input.disabled = reset.disabled = false
            changed()
            problem.textContent = errors[code]
          } else {
            if (input.type !== "checkbox") {
              input.disabled = false
              input.readOnly = true
            }
            reload.hidden = false
          }
          if (!d.open) note.textContent = problem.textContent
        } finally {
          list.inert = refresh.disabled = false
        }
      }
      save.onclick = () => submit(false)
      reset.onclick = () => submit(true)
      d.append(el("strong", "", ctx.host))
      if (f.namespace === "system-prompt")
        d.append(
          el(
            "p",
            "muted",
            tr("加在系统提示词的最前和最后，下一轮对话生效。可以用双花括号引用变量，变量名写错这一轮会失败。"),
          ),
        )
      d.append(warning, latest)
      if (f.key === "enabled") {
        const check = el("label", "tool-row")
        check.append(input, tr("回答下方给出推荐卡片"))
        d.append(check)
      } else d.append(input)
      d.append(problem, row(reload, reset, save))
      d.showModal()
      input.focus()
    }
    void load()
    return () => {
      closed = true
      models?.remove()
      popup?.close()
    }
  },
}
