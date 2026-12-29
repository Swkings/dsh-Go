import type { PresetTemplate } from "../../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import { tr, translatedLabels } from "../i18n"
import { el } from "../ui"

export function presetLabel(text: string, control: HTMLElement) {
  const label = el("label", "", text)
  label.append(control)
  return label
}

function checkbox(label: string, value: boolean) {
  const input = el("input")
  input.type = "checkbox"
  input.checked = value
  const field = el("label", "preset-option")
  field.append(input, label)
  return { field, input }
}

export function presetFields(root: HTMLElement, template: PresetTemplate) {
  root.replaceChildren()
  const prompt = el("textarea", "preset-prompt")
  const complete = checkbox(tr("完整替换系统提示"), template.complete)
  if (template.hasPersona) {
    prompt.value = template.prompt
    prompt.rows = 5
    prompt.spellcheck = false
    root.append(presetLabel(tr("系统提示词"), prompt), complete.field)
  }
  const toggles = (template.rows ?? []).map(item => {
    const label = moduleNames[item.module === "cordis:group" ? item.id : item.module] ?? item.id
    const toggle = checkbox(label, item.enabled)
    if (label !== item.id) toggle.field.append(el("code", "muted", item.id))
    return { ...toggle, kind: item.kind }
  })
  const groups = { tool: tr("工具"), skill: tr("技能"), context: tr("上下文与模式") }
  for (const [kind, title] of Object.entries(groups)) {
    const entries = toggles.filter(item => item.kind === kind)
    if (!entries.length) continue
    const section = el("fieldset")
    const legend = el("legend")
    section.append(legend, ...entries.map(item => item.field))
    const update = () =>
      (legend.textContent =
        title + " · " + entries.filter(item => item.input.checked).length + "/" + entries.length)
    section.onchange = update
    update()
    root.append(section)
  }
  // The visible groups differ from the original order in the Host document.
  return () => ({
    source: template.source,
    prompt: prompt.value === template.prompt ? template.prompt : prompt.value.trim(),
    complete: complete.input.checked,
    enabled: toggles.map(item => item.input.checked),
  })
}

const moduleNames = translatedLabels({
  "@deepseek-ai/dsh-agent-instructions": "工作区指令加载",
  "@deepseek-ai/dsh-time-context": "时间感知",
  "@deepseek-ai/dsh-tool-bash": "Bash 命令工具",
  "@deepseek-ai/dsh-tool-bash-persistent": "持久 Bash 工具",
  "@deepseek-ai/dsh-tool-fs": "文件读写工具",
  "@deepseek-ai/dsh-tool-fs-search": "文件搜索工具",
  "@deepseek-ai/dsh-tool-jobs": "后台任务工具",
  "@deepseek-ai/dsh-tool-schedule": "自动化任务工具",
  "@deepseek-ai/dsh-skill-filesystem": "本地技能加载",
  "@deepseek-ai/dsh-tool-skill": "技能加载工具",
  "@deepseek-ai/dsh-command-goal": "目标管理命令",
  "@deepseek-ai/dsh-tool-goal": "目标管理工具",
  "@deepseek-ai/dsh-plan-mode": "计划模式",
  "@deepseek-ai/dsh-compaction-basic": "上下文压缩",
  "@deepseek-ai/dsh-command-compact": "上下文压缩命令",
  "@deepseek-ai/dsh-tool-ask-user": "向用户提问工具",
  "@deepseek-ai/dsh-tool-todo": "待办清单工具",
  "@deepseek-ai/dsh-tool-web": "网页搜索与读取工具",
  "@deepseek-ai/dsh-tool-present": "文件交付工具",
  "@deepseek-ai/dsh-tool-cordis": "插件 API 查询工具",
  "@deepseek-ai/dsh-tool-subagent": "子代理委派工具",
  "@deepseek-ai/dsh-tool-subagent-control": "子代理控制工具",
  "@deepseek-ai/dsh-tool-workflow": "工作流工具",
  "@deepseek-ai/dsh-plugin-manager/tools": "插件管理工具",
  "@deepseek-ai/dsh-plugin-market/tools": "插件市场工具",
  "@deepseek-ai/dsh-agent-tool-presentation": "工具调用方式",
  "@deepseek-ai/dsh-terminal": "持久终端服务",
  planning: "计划模式",
  compaction: "上下文压缩",
  delegation: "子代理委派",
  "persistent-shell": "持久终端",
})
