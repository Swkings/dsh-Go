import { tr } from "../i18n"
import { SlidersHorizontal } from "lucide"
import { api, rpc } from "../api"
import { maskSecrets } from "../privacy"
import type { Tool } from "../shell"
import { el, errorText, notify } from "../ui"
import { action, card, confirmAction, field, row, sessionSelect } from "./common"
import { mountProviders } from "./providers"

interface Model {
  id: string
  name?: string
  reasoning?: { efforts?: { id: string; name?: string }[] }
}
interface Catalog {
  groups: { id: string; name: string; models: Model[] }[]
  default?: { provider: string; model: string }
  failures: { id: string }[]
}
interface Preset {
  value: string
  name: string
  description?: string
}

function picker(label: string) {
  const select = el("select")
  select.setAttribute("aria-label", label)
  select.add(new Option(label, ""))
  return select
}

async function credentials(section: HTMLElement, reload: () => Promise<void>) {
  async function read(command = "", value = "") {
    const status = await api.credential(command, value)
    section.replaceChildren(
      el("h3", "", tr("DeepSeek API 密钥")),
      el(
        "p",
        "muted",
        status.configured ? (status.writable ? tr("主机已保存密钥") : tr("主机环境已提供密钥")) : tr("尚未配置"),
      ),
    )
    if (status.writable) {
      const input = field(tr("输入密钥，仅保存到当前 DSH 主机"), "password")
      const controls = row(
        input,
        action(
          tr("保存"),
          async () => {
            const key = input.value.trim()
            input.value = ""
            if (!key) throw new Error(tr("请输入密钥"))
            await read("set", key)
          },
          "primary",
        ),
      )
      if (status.configured)
        controls.append(
          action(
            tr("移除"),
            () =>
              confirmAction(tr("移除密钥？"), tr("当前主机上依赖它的会话将无法继续请求模型。"), () =>
                read("unset"),
              ),
            "danger",
          ),
        )
      section.append(controls)
    }
    if (command) await reload()
  }
  await read()
}

async function models(section: HTMLElement, session: HTMLSelectElement, current: () => boolean) {
  const catalog = await rpc<Catalog>("models/catalog")
  if (!current()) return
  const models = picker(tr("选择模型"))
  const effort = picker(tr("默认推理强度"))
  effort.hidden = true
  const items = catalog.groups.flatMap(group =>
    group.models.map(model => ({ provider: group.id, model, name: group.name })),
  )
  for (const [index, item] of items.entries()) {
    models.add(
      new Option(
        maskSecrets((item.name || item.provider) + " · " + (item.model.name || item.model.id)),
        String(index),
      ),
    )
  }
  models.onchange = () => {
    effort.length = 1
    if (models.value) {
      for (const e of items[Number(models.value)].model.reasoning?.efforts ?? []) {
        effort.add(new Option(maskSecrets(e.name || e.id), e.id))
      }
    }
    effort.hidden = effort.length === 1
  }
  const save = action(
    tr("切换模型"),
    async () => {
      if (!session.value || !models.value) throw new Error(tr("请选择会话和模型"))
      const { provider, model } = items[Number(models.value)]
      const reasoningEffort = effort.value
      const result = await rpc("session/selectModel", {
        request: {
          sessionId: session.value,
          provider,
          model: model.id,
          ...(reasoningEffort ? { reasoningEffort } : {}),
        },
      }).catch(() => null)
      if (
        result?.selected?.provider !== provider ||
        result.selected.model !== model.id ||
        (reasoningEffort && result.selected.reasoningEffort !== reasoningEffort)
      )
        throw new Error(tr("主机未返回所选模型"))
      notify(
        tr(
          "已切换到 {0}{1}",
          result.selected.model,
          result.defaultSave?.status === "failed" ? tr("，默认模型保存失败") : "",
        ),
      )
    },
    "primary",
  )
  section.replaceChildren(el("h3", "", tr("会话模型")))
  if (catalog.default)
    section.append(
      el(
        "p",
        "muted",
        maskSecrets(tr("新会话默认使用 {0} / {1}", catalog.default.provider, catalog.default.model)),
      ),
    )
  section.append(
    items.length ? row(models, effort, save) : el("p", "muted", tr("主机没有可用模型，请先配置服务商凭据。")),
  )
  for (const failure of catalog.failures ?? [])
    section.append(el("p", "problem", maskSecrets(failure.id) + " · " + tr("无法读取此服务商的模型。")))
}

// The legacy directory can contain credentials in the path or query.
function directoryOrigin(raw: string) {
  try {
    const url = new URL(raw)
    return url.protocol === "https:" || url.protocol === "http:" ? url.origin : ""
  } catch {
    return ""
  }
}

async function permissions(section: HTMLElement, session: HTMLSelectElement) {
  const catalog = await rpc<{ options: Preset[]; defaultPreset: string }>("permissionPresets/catalog")
  const mode = picker(tr("选择权限预设"))
  for (const preset of catalog.options) mode.add(new Option(preset.name || preset.value, preset.value))
  const description = el("p", "muted")
  mode.onchange = () => {
    description.textContent = catalog.options.find(option => option.value === mode.value)?.description || ""
  }
  const submit = action(tr("更改权限"), () => {
    const agentId = session.value
    if (!agentId || !mode.value) throw new Error(tr("请选择会话和权限"))
    const value = mode.value
    confirmAction(
      tr("更改当前会话权限？"),
      mode.selectedOptions[0].text + " · " + (description.textContent || value),
      async () => {
        const { result } = await rpc("commands/execute", {
          agentId,
          line: "/permission " + value,
          submittedAttachments: [],
        })
        if (result?.kind !== "success") throw new Error(result?.text || tr("主机未确认权限"))
        notify(result.text || tr("已应用预设"))
      },
    )
  })
  section.replaceChildren(
    el("h3", "", tr("权限预设")),
    el("p", "muted", tr("主机默认值 · {0}", catalog.defaultPreset)),
    row(mode, submit),
    description,
  )
}

export const modelSettings: Tool = {
  id: "models",
  get label() {
    return tr("模型与权限")
  },
  get group() {
    return tr("配置")
  },
  icon: SlidersHorizontal,
  requiresConnection: true,
  mount(root, ctx) {
    const account = card(tr("正在读取 DeepSeek 配置…"))
    const head = row(el("h2", "", tr("会话设置")))
    const model = card(tr("正在读取模型…"))
    const permission = card(tr("正在读取权限…"))
    const providers = card(tr("服务商"))
    if (import.meta.env.MODE !== "ohos") root.append(account)
    root.append(head, model, permission)
    let refreshModels: (() => Promise<void>) | undefined
    const dispose = mountProviders(root, ctx.host ?? "", () => {
      void refreshModels?.()
      void directory()
    })
    root.append(providers)
    function issue(target: HTMLElement) {
      return (e: unknown) => target.replaceChildren(el("p", "problem", errorText(e)))
    }
    void sessionSelect(() => {}, ctx.sessionID)
      .then(session => {
        if (!head.isConnected) return
        let generation = 0
        const refresh = () => {
          const request = ++generation
          const current = () => request === generation && model.isConnected
          return models(model, session, current).catch(() => {
            if (current()) model.replaceChildren(el("p", "problem", tr("无法读取此服务商的模型。")))
          })
        }
        refreshModels = refresh
        head.append(session, action(tr("刷新"), refresh))
        if (import.meta.env.MODE !== "ohos") void credentials(account, refresh).catch(issue(account))
        void refresh()
        void permissions(permission, session).catch(issue(permission))
      })
      .catch(issue(head))
    let directoryRequest = 0
    async function directory() {
      const request = ++directoryRequest
      try {
        const list = await rpc("llm/listConfigurableProviders")
        if (request !== directoryRequest || !providers.isConnected) return
        providers.replaceChildren(el("h3", "", tr("服务商")))
        for (const p of list) {
          const detail = p.error ? tr("无法读取此服务商的配置。") : directoryOrigin(p.defaultBaseURL)
          const label = [p.displayName || p.provider, detail].filter(Boolean).join(" · ")
          providers.append(el("p", p.error ? "problem" : "muted", maskSecrets(label)))
        }
      } catch {
        if (request === directoryRequest)
          providers.replaceChildren(el("p", "problem", tr("无法读取此服务商的配置。")))
      }
    }
    void directory()
    return dispose
  },
}
