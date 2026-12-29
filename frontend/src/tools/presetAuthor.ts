import {
  BuildPresetFiles,
  ReadPresetTemplate,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { AgentPreset, PresetDraft } from "../../bindings/github.com/Swkings/dsh-Go/internal/dsh/models"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { showPresetReview } from "./presetReview"
import type { ToolContext } from "../shell"
import { button, el, modal } from "../ui"
import { field, row } from "./common"
import { presetFields, presetLabel } from "./presetFields"
import "./presetAuthor.css"

export type CreatorContext = Pick<ToolContext, "openSession" | "selectedWorkspace">

const problems = translatedLabels({
  "dsh/disconnected": "主机连接已变更，请重新打开预设。",
  "preset/stale": "预设、所属组合包或工作区已变更，请刷新后重试。",
  "preset/private": "预设可能包含凭据，无法发送到创造模式。",
  "preset/attempted": "未能确认创造模式的请求，请先检查对话列表，避免重复提交。",
  "preset/invalid": "请检查名称、标识和说明。名称最多 40 个字符，说明最多 120 个字符。",
})

function slug(text: string) {
  return text
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-/, "")
    .slice(0, 40)
    .replace(/-$/, "")
}

export function presetAuthor(
  ctx: CreatorContext,
  host: string,
  key: string,
  presets: AgentPreset[],
  source?: AgentPreset,
  edit = false,
) {
  const title = edit ? tr("编辑 Agent 预设") : source ? tr("复制 Agent 预设") : tr("新建 Agent 预设")
  const d = modal(title)
  d.classList.add("preset-author")
  const form = el("fieldset")
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const panel = el("div", "preset-review")
  const taken = new Set(presets.map(p => p.id))
  function freeID(stem: string) {
    let value = stem
    for (let n = 2; taken.has(value); n++) {
      const suffix = "-" + n
      value = stem.slice(0, 40 - suffix.length).replace(/-$/, "") + suffix
    }
    return value
  }
  const from = source?.name || source?.id || ""
  const name = field(tr("名称"), "text", edit ? from : source ? tr("{0} 副本", from) : "")
  const id = field(
    tr("标识"),
    "text",
    edit ? source!.id : source ? freeID(slug(source.id).slice(0, 35).replace(/-$/, "") + "-copy") : "",
  )
  name.className = "preset-name"
  id.className = "preset-id"
  id.readOnly = edit
  id.maxLength = 40
  const description = el("textarea", "preset-description")
  description.rows = 2
  description.value = source?.description || ""
  const base = el("select", "preset-base")
  for (const preset of presets) {
    if (!preset.broken && !preset.internal) base.add(new Option(preset.name || preset.id, preset.id))
  }
  if (source || presets.some(p => p.id === "standard" && !p.broken)) base.value = source?.id ?? "standard"
  base.disabled = !!source
  const config = el("div")
  const preview = button(tr("预览"), undefined, "primary preset-preview")
  const retry = button(tr("重试"))
  form.append(
    presetLabel(tr("名称"), name),
    presetLabel(tr("标识") + " · " + tr("小写字母、数字和连字符"), id),
    presetLabel(tr("说明"), description),
    presetLabel(tr("基于"), base),
    config,
    row(retry, preview),
  )
  d.append(el("strong", "", maskSecrets(host)), form, panel, status, problem)

  let dirty = false
  let touched = false
  let busy = false
  let fields: ReturnType<typeof presetFields> | undefined
  id.oninput = () => {
    touched = true
  }
  name.oninput = () => {
    if (!touched && !edit) id.value = freeID(slug(name.value))
  }
  form.oninput = () => {
    dirty = true
    problem.textContent = ""
  }
  function close() {
    if (!dirty || busy) {
      d.close()
      return
    }
    const discard = button(tr("放弃修改"), undefined, "danger")
    const keep = button(tr("继续编辑"))
    const message = el("div")
    message.append(el("p", "", tr("放弃未保存的修改？")), row(keep, discard))
    discard.onclick = () => d.close()
    keep.onclick = () => {
      message.remove()
      form.hidden = false
      name.focus()
    }
    form.hidden = true
    panel.replaceChildren(message)
    keep.focus()
  }
  d.querySelector<HTMLButtonElement>("header button")!.onclick = close
  d.oncancel = e => {
    e.preventDefault()
    close()
  }

  async function run(task: () => Promise<void>) {
    if (busy || !d.open) return
    busy = form.disabled = true
    problem.textContent = ""
    status.textContent = tr("正在处理…")
    try {
      await task()
    } catch (e) {
      if (!d.open) return
      const code = e instanceof Error ? e.message : String(e)
      problem.textContent = problems[code] ?? tr("没能读取预设配置")
      problem.scrollIntoView?.({ block: "nearest" })
    } finally {
      busy = form.disabled = false
      status.textContent = ""
    }
  }
  function load() {
    if (busy) return
    fields = undefined
    config.replaceChildren()
    retry.hidden = true
    preview.disabled = true
    void run(async () => {
      try {
        const result = await ReadPresetTemplate(key, base.value, edit)
        if (!d.open) return
        fields = presetFields(config, result)
        preview.disabled = false
      } finally {
        retry.hidden = !!fields
      }
    })
  }
  base.onchange = () => {
    dirty = true
    load()
  }
  retry.onclick = load

  preview.onclick = () => {
    if (busy || !fields || form.hidden) return
    const draft: PresetDraft = {
      ...fields(),
      baseId: base.value,
      edit,
      id: id.value.trim(),
      name: name.value.trim(),
      description: description.value.trim(),
    }
    if (!draft.name) {
      name.focus()
      problem.textContent = tr("填写名称")
      return
    }
    if (!edit) {
      const invalid = !draft.id
        ? tr("填写标识")
        : draft.id.length > 40
          ? tr("最多 40 个字符")
          : !/^[a-z0-9]+(-[a-z0-9]+)*$/.test(draft.id)
            ? tr("只用小写字母、数字和连字符")
            : taken.has(draft.id)
              ? tr("这个标识已被使用")
              : ""
      if (invalid) {
        id.focus()
        problem.textContent = invalid
        return
      }
    }
    const workspace = ctx.selectedWorkspace?.()
    if (!workspace) {
      problem.textContent = tr("正在同步工作区…")
      return
    }
    void run(async () => {
      const files = await BuildPresetFiles(key, draft, "")
      if (!d.open) return
      showPresetReview({
        panel,
        draft,
        files,
        workspace,
        ctx,
        key,
        run,
        back: () => {
          form.hidden = false
          problem.textContent = ""
          preview.focus()
        },
        started: () => {
          dirty = false
        },
      })
      form.hidden = true
      d.scrollTop = 0
    })
  }
  d.showModal()
  load()
  return d
}
