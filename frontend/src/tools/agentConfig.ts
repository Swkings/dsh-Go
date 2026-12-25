import { tr } from "../i18n"
import { agent } from "../api"
import { el, errorText, modal } from "../ui"
import { action, card, confirmAction, field, row } from "./common"
import type { Frame } from "./agentTranscript"

export type Refresh = () => Promise<void>

export function configPanel(title: string) {
  const dialog = modal(title)
  dialog.classList.add("agent-config")
  const body = el("div", "tool-list")
  const notice = el("p", "problem")
  dialog.append(notice, body)
  dialog.showModal()
  function report(error: unknown) {
    const message = errorText(error)
    const hints: Record<string, string> = {
      "channel-key-required": tr("地址有变动，请重新输入密钥。"),
      "channel-private-endpoints": tr("此渠道有自定义请求头或环境变量，请新建渠道来更换地址。"),
      "api-key-url-invalid": tr("请使用不含账号、查询参数和片段的 HTTPS 地址。本机可使用 HTTP。"),
      "api-key-invalid": tr("密钥应为可打印的 ASCII 字符，不能包含空格。"),
      "unknown-channel": tr("该渠道已被移除，请刷新。"),
      "missing-key": tr("请先为该渠道保存密钥。"),
      "models-unavailable": tr("无法获取模型，请检查渠道地址和密钥。"),
      "bad-request": tr("主机未接受这些设置，请检查名称、协议和必填项。"),
    }
    notice.textContent = hints[message] ?? message
  }
  function run(label: string, task: () => Promise<unknown>, style = "") {
    return action(
      label,
      async () => {
        notice.textContent = ""
        body.inert = true
        try {
          await task()
        } catch (error) {
          report(error)
        } finally {
          body.inert = false
        }
      },
      style,
    )
  }
  return { dialog, body, notice, report, run }
}

export function choice(label: string, options: Record<string, string>, current?: string) {
  const select = el("select")
  select.setAttribute("aria-label", label)
  for (const [id, name] of Object.entries(options)) select.add(new Option(name, id))
  if (current) select.value = current
  return select
}

export function secretInput(dialog: HTMLDialogElement, label: string) {
  const input = field(label, "password")
  input.autocomplete = "new-password"
  dialog.addEventListener(
    "close",
    () => {
      input.value = ""
    },
    { once: true },
  )
  return input
}

function editKey(backend: string, changed: Refresh, existing?: Frame) {
  const { dialog, body } = configPanel(existing ? tr("更新 API 密钥") : tr("添加 API 密钥"))
  const name = field(tr("名称"), "text", existing?.name)
  name.readOnly = !!existing
  const key = secretInput(dialog, tr("API 密钥"))
  const base = field(tr("服务地址"), "url", existing?.baseUrl)
  const pi = backend === "acp:pi"
  const needsBase = backend !== "acp:agy"
  const model = field(pi ? tr("模型 ID，以逗号分隔") : tr("默认模型（可选）"), "text", existing?.model)
  const api = choice(
    tr("API 协议"),
    {
      "openai-completions": "OpenAI Chat Completions",
      "openai-responses": "OpenAI Responses",
      "anthropic-messages": "Anthropic Messages",
      "google-generative-ai": "Google Gemini",
    },
    existing?.api,
  )
  body.append(name, key)
  if (needsBase) body.append(base, model)
  if (pi) body.append(api)
  body.append(
    el(
      "small",
      "",
      pi
        ? tr("由 Pi 写入此电脑的提供商配置。在会话中选择对应模型。")
        : tr("保存后将由新建会话使用，运行中的会话保持原配置。"),
    ),
    action(
      tr("保存密钥"),
      () =>
        confirmAction(tr("保存到本机"), tr("同名密钥会被替换。请确认服务地址可信。"), async () => {
          if (!key.value || !name.value.trim() || (needsBase && !base.value.trim()) || (pi && !model.value.trim()))
            throw new Error(tr("请填写必填项。"))
          await agent("api-key-save", {
            backend,
            name: name.value.trim(),
            key: key.value,
            ...(needsBase ? { baseUrl: base.value.trim(), model: model.value.trim() } : {}),
            ...(pi ? { api: api.value } : {}),
          })
          key.value = ""
          dialog.close()
          await changed()
        }),
      "primary",
    ),
  )
}

export function keysFor(backend: Frame, refresh: Refresh) {
  const { dialog, body, report, run } = configPanel(tr("{0} · API 密钥", backend.label))
  const id = backend.id
  const pi = id === "acp:pi"
  const entries = el("div", "tool-list")
  const changed = async () => {
    await Promise.all([read(), refresh()])
  }
  async function change(op: string, keyId: string | null) {
    await agent(op, { backend: id, keyId })
    await changed()
  }
  async function read() {
    const { keys, active } = await agent("api-keys", { backend: id })
    if (!dialog.open) return
    entries.replaceChildren()
    if (!pi && active) entries.append(run(tr("改用 CLI 账号或环境配置"), () => change("api-key-use", null)))
    if (!keys.length) entries.append(el("p", "muted", tr("尚未保存密钥。")))
    for (const key of keys) {
      const item = card(
        key.name + (active === key.id ? tr(" · 使用中") : ""),
        [key.baseUrl, key.model].filter(Boolean).join(" · "),
      )
      const controls = row(
        action(tr("更新"), () => editKey(id, changed, key)),
        action(
          tr("删除"),
          () =>
            confirmAction(
              tr("删除密钥"),
              tr("移除 {0} 在此 Agent 上的密钥。其他渠道的独立副本仍会保留。", key.name),
              () => change("api-key-remove", key.id),
            ),
          "danger",
        ),
      )
      if (!pi && key.id !== active) controls.prepend(run(tr("使用"), () => change("api-key-use", key.id)))
      item.append(controls)
      entries.append(item)
    }
  }
  body.append(
    row(
      action(tr("添加密钥"), () => editKey(id, changed), "primary"),
      run(tr("刷新"), read),
    ),
    el("small", "", tr("这些密钥仅由本机主机管理。已绑定模型渠道的密钥请在「模型渠道」中更新。")),
    entries,
  )
  void read().catch(report)
}

export function customAgents(refresh: Refresh) {
  const { dialog, body, report, run } = configPanel(tr("自定义 ACP"))
  const entries = el("div", "tool-list")
  const label = field(tr("显示名称"))
  const command = field(tr("本机可执行文件路径或命令名"))
  const args = el("textarea")
  args.placeholder = tr("每行一个参数，无需引号，保留行内空格")
  args.setAttribute("aria-label", tr("命令参数"))
  args.spellcheck = false
  const changed = async () => {
    await Promise.all([read(), refresh()])
  }
  async function read() {
    const { agents } = await agent("custom-agents")
    if (!dialog.open) return
    entries.replaceChildren()
    for (const item of agents) {
      const panel = card(item.label, item.command)
      panel.append(
        action(
          tr("移除"),
          () =>
            confirmAction(
              tr("移除自定义 ACP"),
              tr("后续不能再通过此配置打开 {0}。已运行的会话将继续。", item.label),
              async () => {
                await agent("custom-agent-remove", { backend: item.id })
                await changed()
              },
            ),
          "danger",
        ),
      )
      entries.append(panel)
    }
  }
  body.append(
    label,
    command,
    args,
    el("small", "", tr("主机会直接执行该程序。只添加可信的本机程序，参数会明文保存，请勿填写密钥。")),
    row(
      action(
        tr("添加 ACP"),
        () =>
          confirmAction(
            tr("允许本机运行该程序？"),
            tr("添加后将检测此程序，打开会话时可使用当前用户权限。"),
            async () => {
              if (!command.value.trim() || !label.value.trim()) throw new Error(tr("请填写显示名称和命令。"))
              await agent("custom-agent-add", {
                agent: {
                  label: label.value.trim(),
                  command: command.value.trim(),
                  args: args.value ? args.value.split("\n") : [],
                },
              })
              label.value = command.value = args.value = ""
              await changed()
            },
          ),
        "primary",
      ),
      run(tr("刷新"), read),
    ),
    entries,
  )
  void read().catch(report)
}
