import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Persona, Preset } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { el, errorText } from "../ui"
import { action, field, row } from "./common"
import { tavernError } from "./tavernError"

export async function editPrompts(
  dialog: HTMLDialogElement,
  cardID: string,
  id: string,
  apply: () => Promise<void>,
) {
  const form = el("fieldset", "tavern-library tavern-prompts")
  const status = el("p", "muted", tr("正在加载…"))
  status.setAttribute("role", "status")
  dialog.append(status, form)
  dialog.showModal()

  function failure(e: unknown) {
    const message = errorText(e)
    status.className = "problem"
    status.textContent = message.includes("tavern/invalid-preset")
      ? tr("无法解析预设，请选择 SillyTavern 聊天补全预设 JSON。")
      : tavernError(e)
  }
  const settings = await service.TavernPrompts(cardID, id).catch(failure)
  if (!settings || !dialog.open) return
  status.textContent = tr("仅应用于当前对话。发送前请核对提示词与人设，模型会收到这些内容。")
  const presets = new Map<string, Preset>()
  const preset = el("select")
  preset.setAttribute("aria-label", tr("酒馆预设"))
  preset.add(new Option(tr("默认"), ""))
  const preview = el("details", "tavern-notes")
  const content = el("p", "muted")
  preview.append(el("summary", "", tr("提示词预览")), content)
  function add(p: Preset) {
    if (!presets.has(p.id)) preset.add(new Option(p.name, p.id))
    presets.set(p.id, p)
  }
  function show() {
    content.textContent = maskSecrets(presets.get(preset.value)?.preview ?? "")
    preview.hidden = !content.textContent
  }
  for (const p of settings.presets ?? []) add(p)
  preset.value = settings.choice.presetId
  preset.onchange = show
  show()

  const load = action(tr("导入预设"), async () => {
    if (!dialog.open) return
    form.disabled = true
    try {
      const p = await service.TavernImportPreset()
      if (!p || !dialog.open) return
      add(p)
      preset.value = p.id
      show()
      preview.open = true
      status.className = "muted"
      status.textContent = tr("预设已加入本机预设库。保存后才会应用于当前对话。")
    } catch (e) {
      failure(e)
    } finally {
      form.disabled = false
    }
  })

  const person = el("select")
  person.setAttribute("aria-label", tr("选择人设"))
  person.add(new Option(tr("当前对话自定义"), ""))
  const personas = settings.personas ?? []
  for (const p of personas) person.add(new Option(p.name, p.id))
  const name = field(tr("人设名称，留空沿用原名"))
  const description = el("textarea")
  description.placeholder = tr("人设描述")
  description.setAttribute("aria-label", description.placeholder)
  const auto = el("input")
  auto.type = "checkbox"
  const injection = el("label", "tool-row")
  injection.append(auto, tr("将人设描述自动加入提示词"))
  let position = 0
  let custom = settings.choice.persona.id ? undefined : settings.choice.persona
  function read(): Persona {
    return {
      id: person.value,
      name: name.value,
      description: description.value,
      descriptionPosition: auto.checked ? 0 : position || 9,
    }
  }
  function fill(p?: Persona) {
    person.value = p?.id ?? ""
    name.value = p?.name ?? ""
    description.value = p?.description ?? ""
    position = p?.descriptionPosition ?? 0
    auto.checked = position === 0
  }
  fill(settings.choice.persona)
  person.onchange = () => fill(person.value ? personas.find(p => p.id === person.value) : custom)
  name.oninput =
    description.oninput =
    auto.onchange =
      () => {
        person.value = ""
        custom = read()
      }
  const save = action(
    tr("保存"),
    async () => {
      if (!dialog.open) return
      form.disabled = true
      try {
        await service.TavernSetPrompts(cardID, id, {
          presetId: preset.value,
          persona: { ...read(), name: name.value.trim() },
        })
        await apply()
        dialog.close()
      } catch (e) {
        failure(e)
      } finally {
        form.disabled = false
      }
    },
    "primary",
  )
  form.append(
    row(preset, load),
    preview,
    row(person),
    name,
    description,
    injection,
    row(
      save,
      action(tr("清除人设"), () => {
        custom = undefined
        fill()
      }),
    ),
  )
}
