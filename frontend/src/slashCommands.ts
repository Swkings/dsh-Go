import { tr } from "./i18n"
import { maskSecrets } from "./privacy"

export interface SlashRow {
  name: string
  definitionId?: string
  description?: string
  hint?: string
  takesInput?: boolean
  skill?: boolean
}

export interface SlashChoice extends SlashRow {
  kind: "app" | "host" | "skill"
  label: string
}

const order = [
  "new",
  "model",
  "compact",
  "permission",
  "plan",
  "goal",
  "feedback",
  "export",
  "terminal",
  "features",
]

export function appCommands(): SlashChoice[] {
  return [
    { name: "new", label: tr("新对话"), description: tr("开始一个新对话"), kind: "app" },
    { name: "model", label: tr("模型"), description: tr("切换模型与思考深度"), kind: "app" },
    { name: "export", label: tr("导出日志"), description: tr("将当前会话日志保存为 ZIP"), kind: "app" },
    { name: "terminal", label: tr("终端"), description: tr("在这个对话的文件夹里打开终端"), kind: "app" },
    { name: "features", label: tr("全部功能"), description: tr("打开功能菜单"), kind: "app" },
  ]
}

export function builtins(): SlashChoice[] {
  return [
    {
      kind: "host",
      name: "compact",
      definitionId: "@deepseek-ai/dsh-command-compact",
      label: tr("压缩"),
      description: tr("压缩以上对话内容，腾出上下文"),
    },
    {
      kind: "host",
      name: "permission",
      definitionId: "@deepseek-ai/dsh-permission-presets",
      label: tr("权限"),
      description: tr("切换权限预设（沙箱模式与审批策略）"),
      takesInput: true,
      hint: tr("<预设名>"),
    },
    {
      kind: "host",
      name: "plan",
      definitionId: "@deepseek-ai/dsh-plan-mode",
      label: tr("计划"),
      description: tr("进入或退出计划模式"),
      takesInput: true,
      hint: tr("[off | 要求]"),
    },
    {
      kind: "host",
      name: "goal",
      definitionId: "@deepseek-ai/dsh-command-goal",
      label: tr("目标"),
      description: tr("设置或查看长期任务目标"),
      takesInput: true,
      hint: tr("[目标 | clear | pause | resume]"),
    },
    {
      kind: "host",
      name: "feedback",
      definitionId: "@deepseek-ai/dsh-command-feedback",
      label: tr("反馈"),
      description: tr("发送关于当前对话的反馈"),
      takesInput: true,
      hint: tr("<内容>"),
    },
  ]
}

export function catalog(rows: SlashRow[]) {
  const choices = appCommands()
  const faces = builtins()
  const seen = new Set(choices.map(choice => choice.name))
  // Only first-party descriptors get a translated name. A host override can
  // have the same command name but different semantics and arguments.
  for (const row of [...rows.filter(r => !r.skill), ...rows.filter(r => r.skill)]) {
    const name = row.name
    const key = name.toLowerCase()
    if (!name || /[\s/]/.test(name) || seen.has(key) || maskSecrets(name) !== name) continue
    seen.add(key)
    const face =
      !row.skill &&
      faces.find(item => item.name === name && (!row.definitionId || row.definitionId === item.definitionId))
    const takesInput = row.skill || (row.takesInput ?? row.hint !== undefined)
    choices.push({
      ...row,
      takesInput,
      kind: row.skill ? "skill" : "host",
      label: face ? face.label : name,
      description: face ? face.description : maskSecrets(row.description ?? ""),
      hint: takesInput && !row.skill ? (face && face.hint) || maskSecrets(row.hint ?? "") : undefined,
    })
  }
  const rank = (choice: SlashChoice) => {
    const index = order.indexOf(choice.name)
    return index < 0 ? order.length : index
  }
  return choices.sort((a, b) => rank(a) - rank(b))
}

export function parse(text: string) {
  const line = text.trimStart()
  if (!line.startsWith("/")) return
  const end = line.search(/\s/)
  return {
    token: line.slice(1, end < 0 ? undefined : end),
    rest: end < 0 ? "" : line.slice(end),
    leading: text.length - line.length,
  }
}

export function exact(choices: SlashChoice[], token: string) {
  const key = token.toLowerCase()
  return choices.find(item => item.name.toLowerCase() === key || item.label.toLowerCase() === key)
}

export function matches(choices: SlashChoice[], token: string) {
  if (!token) return choices
  const query = token.toLowerCase()
  const groups: SlashChoice[][] = [[], [], [], []]
  for (const item of choices) {
    const name = item.name.toLowerCase()
    const label = item.label.toLowerCase()
    if (name.startsWith(query)) groups[0].push(item)
    else if (label.startsWith(query)) groups[1].push(item)
    else if (name.includes(query) || label.includes(query)) groups[2].push(item)
    else {
      let at = -1
      for (const char of query) {
        at = name.indexOf(char, at + 1)
        if (at < 0) break
      }
      if (at >= 0) groups[3].push(item)
    }
  }
  return groups.flat()
}
