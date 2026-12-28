import { api, type ProviderDraft, type ProviderModel } from "../api"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, modal } from "../ui"
import { choice, secretInput } from "./agentConfig"
import { field } from "./common"

export const protocols: Record<string, string> = {
  "openai-completions": "OpenAI Chat Completions",
  "openai-responses": "OpenAI Responses",
  "anthropic-messages": "Anthropic Messages",
}

export function providerDialog(title: string, style: string, host: string) {
  const dialog = modal(title)
  dialog.classList.add("agent-config", style)
  const body = el("div", "tool-list")
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  const status = el("small")
  status.setAttribute("role", "status")
  dialog.append(body, status, problem)
  if (host) body.append(el("strong", "", maskSecrets(host)))
  return { dialog, body, problem, status }
}

export function providerForm(
  form: ReturnType<typeof providerDialog>,
  discover: (task: (connection: string) => Promise<void>) => void,
  create: (draft: ProviderDraft) => void,
) {
  const { body, dialog, problem } = form
  const name = field(tr("名称（留空使用主机名）"))
  const protocol = choice(tr("API 协议"), protocols)
  const base = field(tr("服务地址"), "url")
  const manual = el("textarea")
  manual.rows = 3
  manual.spellcheck = false
  manual.placeholder = tr("模型 ID，每行一个")
  manual.setAttribute("aria-label", manual.placeholder)
  const details = el("details", "agent-details")
  const query = el("div", "tool-list")
  const key = secretInput(dialog, tr("API 密钥（可选）"))
  const fetch = button(tr("获取模型"), undefined, "provider-discover")
  const candidates = el("div", "tool-list provider-candidates")
  const selected = new Map<string, ProviderModel>()
  const save = button(tr("创建服务商"), undefined, "primary")
  query.append(
    el("small", "", tr("主机将向上方地址请求模型列表。此次输入的密钥仅用于查询，不会保存。")),
    key,
    fetch,
  )
  details.append(el("summary", "", tr("从服务地址获取模型")), query)
  body.append(name, protocol, base, manual, details, candidates, save)

  function clearModels() {
    selected.clear()
    candidates.replaceChildren()
  }

  // A round trip back to the same URL must not revive an earlier query.
  let generation = 0
  base.oninput = protocol.onchange = () => {
    generation++
    clearModels()
    problem.textContent = key.value ? tr("地址有变动，请重新输入密钥。") : ""
    key.value = ""
  }
  fetch.onclick = () => {
    if (!base.value.trim()) {
      problem.textContent = tr("请填写必填项。")
      base.focus()
      return
    }
    const operation = generation
    const url = base.value.trim()
    const format = protocol.value
    const current = () =>
      dialog.open && generation === operation && base.value.trim() === url && protocol.value === format
    const password = key.value.trim()
    key.value = ""
    discover(async connection => {
      if (!current()) return
      const result = await api.discoverProvider(connection, format, url, password)
      if (!current()) return
      // Creation normalizes a pasted endpoint once. Carry over only the
      // discovery fallback, so repeated path suffixes are not stripped twice.
      if (result.baseURL === url.replace(/\/+$/, "") + "/v1") base.value = result.baseURL
      clearModels()
      for (const model of result.models) {
        const label = el("label", "tool-row")
        const checkbox = el("input")
        checkbox.type = "checkbox"
        checkbox.onchange = () => {
          if (checkbox.checked) selected.set(model.id, model)
          else selected.delete(model.id)
        }
        const text = model.name && model.name !== model.id ? model.name + " · " + model.id : model.id
        label.append(checkbox, el("span", "", maskSecrets(text)))
        candidates.append(label)
      }
      if (!candidates.childElementCount) candidates.append(el("small", "", tr("未发现模型，可手动填写。")))
    })
  }
  save.onclick = () => {
    const models = new Map<string, ProviderModel>()
    for (const line of manual.value.split("\n")) {
      const id = line.trim()
      if (id) models.set(id, { id })
    }
    for (const [id, model] of selected) models.set(id, model)
    if (!base.value.trim() || !models.size) {
      problem.textContent = !base.value.trim() ? tr("请填写必填项。") : tr("请填写或选择至少一个模型。")
      const target = !base.value.trim() ? base : manual
      target.focus()
      return
    }
    key.value = ""
    create({
      name: name.value.trim(),
      api: protocol.value,
      baseURL: base.value.trim(),
      models: [...models.values()],
    })
  }
}
