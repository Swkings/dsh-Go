import type {
  SubagentModels,
  SubagentRoute,
  SubagentCandidate,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import {
  ReadSubagentModels,
  EditSubagentModels,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, errorText } from "../ui"
import "./subagentModels.css"

const same = (a: SubagentRoute, b: SubagentRoute) => a.provider === b.provider && a.model === b.model

function groups(state: SubagentModels) {
  const result = new Map<string, SubagentCandidate[]>()
  for (const option of state.catalog ?? []) {
    const provider = option.route.provider
    const group = result.get(provider) ?? []
    if (!result.has(provider)) result.set(provider, group)
    group.push(option)
  }
  return result
}

export async function mountSubagentModels(
  section: HTMLElement,
  connection: string,
  openModels: () => void,
  errors: Record<string, string>,
) {
  const fields = el("fieldset", "subagent-options")
  fields.setAttribute("aria-label", tr("子代理模型"))
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const retry = button(tr("重新读取"))
  section.append(fields, status, retry)

  async function update(load: () => Promise<SubagentModels>, pending = false, write = false, prior?: number) {
    if (!section.parentNode) return
    fields.disabled = retry.hidden = true
    status.textContent = write ? tr("正在保存…") : tr("正在读取…")
    try {
      const next = await load()
      if (!section.parentNode) return
      if (!next.available) {
        if (prior != null || write) throw new Error("settings/conflict")
        section.remove()
        return
      }
      // Waiting for the first pick is local. A competing edit invalidates that
      // intent before the switch and selection can be committed together.
      const changed = prior != null && prior !== next.revision
      draw(next, pending && !changed && next.writable && !next.enabled && !next.allowedModels?.length)
      status.textContent = changed ? errors["settings/conflict"] : write ? tr("写入后已核对") : ""
    } catch (e) {
      if (!section.parentNode) return
      status.textContent = errors[errorText(e)] ?? (write ? errors["settings/unknown"] : tr("无法读取主机设置。"))
      retry.hidden = false
      retry.onclick = () => read()
    }
  }

  function read(pending = false, prior?: number) {
    return update(() => ReadSubagentModels(connection, pending), pending, false, prior)
  }

  function draw(state: SubagentModels, pending: boolean) {
    fields.replaceChildren()
    fields.disabled = !state.writable
    const saved = state.allowedModels ?? []
    const on = state.enabled || pending

    function edit(kind: "enable" | "disable" | "add" | "remove", route?: SubagentRoute) {
      return update(
        () => EditSubagentModels(connection, state.revision, kind, route?.provider ?? "", route?.model ?? ""),
        false,
        true,
      )
    }
    function checkbox(label: string, checked: boolean, act: () => void, detail?: string) {
      const line = el("label", "tool-row")
      const check = el("input")
      check.type = "checkbox"
      check.checked = checked
      check.onchange = () => {
        check.checked = checked
        if (fields.disabled || !fields.contains(check) || !section.parentNode) return
        act()
      }
      const name = el("span", "", maskSecrets(label))
      if (detail) name.append(el("small", "muted", maskSecrets(detail)))
      line.append(check, name)
      fields.append(line)
    }
    checkbox(tr("允许 AI 给子代理选模型"), on, () => {
      if (pending) {
        draw(state, false)
        status.textContent = ""
        retry.hidden = true
      } else if (!state.enabled && !saved.length) void read(true, state.revision)
      else void edit(on ? "disable" : "enable")
    })
    if (!state.writable) fields.append(el("small", "muted", tr("只读")))
    if (!on) return
    fields.append(el("p", "muted", pending ? tr("选一个模型后生效") : tr("关闭后保留已选模型。")))
    if (state.catalogUnavailable) {
      fields.append(el("p", "problem", tr("没能读取模型")))
      retry.hidden = false
      retry.onclick = () => read(pending, state.revision)
    } else if (!state.catalog?.length && !saved.length) {
      fields.append(el("p", "muted", tr("还没有可选的模型")))
      if (state.writable) {
        const models = button(tr("接入模型"))
        models.onclick = openModels
        fields.append(models)
      }
    }
    function pick(route: SubagentRoute, selected: boolean) {
      if (selected && saved.length === 1) {
        status.textContent = tr("至少保留一个模型")
        return
      }
      void edit(selected ? "remove" : "add", route)
    }
    const offered = groups(state)
    for (const options of offered.values()) {
      fields.append(el("strong", "", maskSecrets(options[0].providerName)))
      for (const { route, modelName } of options) {
        const checked = saved.some(r => same(route, r))
        checkbox(
          modelName,
          checked,
          () => pick(route, checked),
          route.model === modelName ? undefined : route.model,
        )
      }
    }
    const absent = saved.filter(route => !offered.get(route.provider)?.some(m => same(m.route, route)))
    if (absent.length) {
      fields.append(el("strong", "", state.catalogUnavailable ? tr("已选模型") : tr("已保存但当前不可用")))
      for (const route of absent) checkbox(route.model, true, () => pick(route, true), route.provider)
    }
  }
  await read()
}
