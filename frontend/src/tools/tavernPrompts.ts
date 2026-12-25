import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type {
  Persona,
  PersonaLibrary,
  Preset,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { el, errorText, modal } from "../ui"
import { action, confirmAction, field, row } from "./common"
import { tavernError } from "./tavernError"
import { generationFields } from "./tavernParams"
import "./tavernPersona.css"

export async function editPrompts(
  dialog: HTMLDialogElement,
  cardID: string,
  id: string,
  apply: () => Promise<void>,
  changed?: (library: PersonaLibrary) => void,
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
      : personaError(e)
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
    if (!presets.has(p.id)) preset.add(new Option(maskSecrets(p.name), p.id))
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
  let personas = settings.personas ?? []
  const fields = personaFields(() => {
    person.value = ""
    custom = fields.read("")
  })
  let custom = settings.choice.persona.id ? undefined : settings.choice.persona
  personaOptions(person, settings)
  person.value = settings.choice.persona.id
  fields.fill(settings.choice.persona)
  person.onchange = () => fields.fill(person.value ? personas.find(p => p.id === person.value) : custom)
  const manage = action(tr("人设库"), () => {
    if (!dialog.open) return
    const child = modal(tr("人设库"))
    closeWith(dialog, child)
    return editPersonaLibrary(child, library => {
      changed?.(library)
      if (!dialog.open) return
      const current = fields.read(person.value)
      personas = library.personas ?? []
      personaOptions(person, library)
      // Do not replace this chat’s snapshot or any unsaved fields on library edits.
      const match = personas.find(p => p.id === current.id)
      if (
        match &&
        match.name === current.name &&
        match.description === current.description &&
        match.descriptionPosition === current.descriptionPosition
      ) {
        person.value = match.id
      } else if (current.id) {
        custom = { ...current, id: "" }
      }
    })
  })
  const params = generationFields(settings.effective, settings.choice.overrides)
  const save = action(
    tr("保存"),
    async () => {
      if (!dialog.open || !fields.valid()) return
      const parameters = params.read()
      if (!parameters) return
      form.disabled = true
      try {
        await service.TavernSetPrompts(cardID, id, {
          presetId: preset.value,
          persona: fields.read(person.value),
          ...parameters,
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
    row(person, manage),
    ...fields.nodes,
    params.panel,
    row(
      save,
      action(tr("清除人设"), () => {
        custom = undefined
        person.value = ""
        fields.fill()
      }),
    ),
  )
}

function personaError(e: unknown) {
  return errorText(e).includes("tavern/invalid-persona")
    ? tr("找不到人设或数据无效，请重新打开人设库。")
    : tavernError(e)
}

function closeWith(parent: HTMLDialogElement, child: HTMLDialogElement) {
  const close = () => child.close()
  parent.addEventListener("close", close, { once: true })
  child.addEventListener("close", () => parent.removeEventListener("close", close), { once: true })
}

function personaName(p: Persona) {
  return maskSecrets(p.name).trim() || tr("未命名人设")
}

function personaOptions(select: HTMLSelectElement, library: PersonaLibrary) {
  select.length = 1
  for (const p of library.personas ?? []) {
    const suffix = p.id === library.defaultPersonaId ? tr(" · 默认") : ""
    select.add(new Option(personaName(p) + suffix, p.id))
  }
}

function personaFields(onEdit: () => void) {
  const name = field(tr("人设名称，留空沿用原名"))
  const description = el("textarea")
  description.placeholder = tr("人设描述")
  description.setAttribute("aria-label", description.placeholder)
  const auto = el("input")
  auto.type = "checkbox"
  const injection = el("label", "tool-row")
  injection.append(auto, tr("将人设描述自动加入提示词"))
  const warning = el("span", "problem")
  warning.setAttribute("role", "alert")
  let position = 0
  function valid() {
    const sensitive = [name, description].some(f => maskSecrets(f.value) !== f.value || f.value.includes("••••••"))
    warning.textContent = sensitive ? tr("先移除疑似凭据，再保存人设。") : ""
    warning.hidden = !sensitive
    return !sensitive
  }
  function fill(p?: Persona) {
    name.value = maskSecrets(p?.name ?? "")
    description.value = maskSecrets(p?.description ?? "")
    position = p?.descriptionPosition ?? 0
    auto.checked = position === 0
    valid()
  }
  function read(id: string): Persona {
    return {
      id,
      name: name.value,
      description: description.value,
      descriptionPosition: auto.checked ? 0 : position || 9,
    }
  }
  name.oninput =
    description.oninput =
    auto.onchange =
      () => {
        valid()
        onEdit()
      }
  return { nodes: [name, description, injection, warning], fill, read, valid }
}

export async function editPersonaLibrary(dialog: HTMLDialogElement, changed: (library: PersonaLibrary) => void) {
  const form = el("fieldset", "tavern-library tavern-prompts tavern-personas")
  const status = el("p", "muted", tr("正在加载…"))
  status.setAttribute("role", "status")
  dialog.append(el("p", "muted", tr("默认人设只用于新建对话。修改或删除库中人设不会更改已有对话。")), form, status)
  dialog.showModal()

  const select = el("select")
  select.setAttribute("aria-label", tr("选择人设"))
  select.add(new Option(tr("新建人设"), ""))
  const fields = personaFields(() => {
    status.textContent = ""
    setDefault.disabled = true
  })
  let library: PersonaLibrary
  const selected = () => library.personas?.find(p => p.id === select.value)
  function show() {
    const p = selected()
    fields.fill(p)
    save.textContent = p ? tr("保存修改") : tr("保存到人设库")
    setDefault.hidden = remove.hidden = !p
    setDefault.disabled = !fields.valid()
    setDefault.textContent = p?.id === library.defaultPersonaId ? tr("取消默认") : tr("设为默认")
    status.textContent = ""
  }
  select.onchange = show

  async function refresh(id?: string) {
    form.disabled = true
    try {
      library = await service.TavernPersonas()
      if (id !== undefined) changed(library)
      if (!dialog.open) return
      personaOptions(select, library)
      select.value = id ?? library.defaultPersonaId
      show()
      status.className = "muted"
      if (id !== undefined) status.textContent = tr("已更新人设库。")
      form.disabled = false
    } catch (e) {
      status.className = "problem"
      status.textContent = id === undefined ? personaError(e) : tr("已保存更改，无法刷新人设库。请重新打开。")
    }
  }

  async function write(change: () => Promise<string>) {
    if (!dialog.open || form.disabled) return
    form.disabled = true
    try {
      await refresh(await change())
    } catch (e) {
      status.className = "problem"
      status.textContent = personaError(e)
      form.disabled = false
    }
  }
  const save = action(
    tr("保存到人设库"),
    () => {
      if (fields.valid()) return write(async () => (await service.TavernSavePersona(fields.read(select.value))).id)
    },
    "primary",
  )
  const setDefault = action(tr("设为默认"), () =>
    write(async () => {
      const id = select.value
      await service.TavernSetDefaultPersona(id === library.defaultPersonaId ? "" : id)
      return id
    }),
  )
  const remove = action(
    tr("删除"),
    () => {
      const p = selected()
      if (!dialog.open || !p) return
      const confirmation = confirmAction(
        tr("确认删除"),
        tr("从人设库永久删除「{0}」？已有对话将保留原人设。", personaName(p)),
        async () => {
          if (!confirmation.open || select.value !== p.id) return
          await write(async () => {
            await service.TavernDeletePersona(p.id)
            return ""
          })
        },
      )
      closeWith(dialog, confirmation)
    },
    "danger",
  )
  form.append(select, ...fields.nodes, row(save, setDefault, remove))
  await refresh()
}
