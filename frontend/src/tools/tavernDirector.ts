import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Channel, DirectorState } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { locale, tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { field, row } from "./common"
import { directorPermissions } from "./tavernDirectorPermissions"
import { tavernError } from "./tavernError"
import { directorText, showEvents } from "./tavernEvents"
import { showSecrets } from "./tavernSecrets"
import { packStoryNotice, showStory } from "./tavernStory"
import "./tavernDirector.css"

function showResult(
  result: HTMLElement,
  { output, stale, updatedAt }: DirectorState,
  insert: (text: string) => void,
) {
  result.replaceChildren()
  if (!output) {
    result.append(el("p", "muted", tr("还没有导演建议。")))
    return
  }
  result.append(el("small", "muted", tr("上次生成 · {0}", new Date(updatedAt).toLocaleString(locale()))))
  if (stale) result.append(el("p", "muted", tr("对话已变化，上次结果仅供参考。请重新生成建议。")))
  if (output.beat.trim()) result.append(el("p", "tavern-beat", directorText(output.beat.trim())))
  if (!stale && output.suggestions?.length) {
    result.append(el("small", "muted", tr("点击建议追加到草稿，不会自动发送。")))
    for (const item of output.suggestions) {
      const text = directorText(item.text.trim())
      if (!text) continue
      const choice = button(text, undefined, "tavern-suggestion")
      if (item.risk.trim()) choice.append(el("small", "muted", tr("风险 · {0}", directorText(item.risk.trim()))))
      choice.onclick = () => {
        if (result.contains(choice)) insert(text)
      }
      result.append(choice)
    }
  }
  if (output.notes.trim()) {
    const notes = el("details", "tavern-notes")
    notes.append(el("summary", "", tr("私密笔记")), el("p", "", directorText(output.notes.trim())))
    result.append(notes)
  }
}

export function showDirector(
  dialog: HTMLDialogElement,
  cardID: string,
  id: string,
  channel: Channel,
  draft: HTMLTextAreaElement,
  saved: () => Promise<void>,
) {
  const auto = field(tr("自动导演"), "checkbox")
  const toggle = el("label", "tool-row")
  toggle.append(auto, tr("自动导演"))
  const every = field(tr("每隔几轮生成"), "number")
  every.min = "1"
  every.max = "1000"
  every.required = true
  const label = el("label", "tool-row")
  label.append(tr("每隔几轮生成"), every)
  const save = button(tr("保存频率"))
  const run = button(tr("生成建议"), undefined, "primary")
  const stop = button(tr("停止生成"))
  const status = el("span", "muted")
  status.setAttribute("role", "status")
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  const failure = el("p", "problem")
  const story = el("section", "tavern-story")
  const events = el("section", "tavern-events")
  const secrets = el("section", "tavern-secrets")
  const result = el("section", "tavern-director-result")
  let state: DirectorState | undefined
  let timer: number | undefined
  let cancel: (() => void) | undefined
  let saving = false
  const permissions = directorPermissions(cardID, id, (enabled, write) => {
    if (!dialog.open || saving) return
    if (!enabled) cancel?.()
    void persist(write, "codes-only")
  })

  function insert(text: string) {
    if (!dialog.open || saving) return
    if (draft.value && !draft.value.endsWith("\n")) draft.value += "\n"
    draft.value += text
    dialog.close()
    draft.focus()
    draft.setSelectionRange(draft.value.length, draft.value.length)
  }

  function controls() {
    const busy = !state || saving || !!cancel
    auto.disabled = busy
    permissions.controls(!state || saving, !!cancel || !!state?.running)
    every.disabled = save.disabled = busy || !!state?.running
    run.disabled = busy || !!state?.running || !channel.model || !channel.endpoint
    stop.hidden = !cancel
    status.textContent =
      state?.running && state.enabled
        ? tr("自动导演正在生成，关闭自动导演可停止。")
        : cancel || state?.running
          ? tr("正在生成…")
          : ""
  }

  function display(next: DirectorState) {
    if (!dialog.open) return
    window.clearTimeout(timer)
    const grantChanged =
      state?.memoryEnabled !== next.memoryEnabled ||
      state?.packStateEventsEnabled !== next.packStateEventsEnabled ||
      state?.packPromptsEnabled !== next.packPromptsEnabled
    if (!state || state.updatedAt !== next.updatedAt || state.stale !== next.stale || grantChanged)
      showResult(result, next, insert)
    permissions.display(next)
    showStory(story, next.story)
    showEvents(events, next.events, next.enabled, next.packStateEventsAvailable)
    showSecrets(secrets, next.secrets)
    state = next
    auto.checked = next.enabled
    every.value = String(next.every)
    failure.textContent = next.failure ? tavernError(next.failure) : ""
    controls()
    if (next.running) timer = window.setTimeout(read, 1000)
  }

  async function read() {
    const previous = state
    try {
      const next = await service.TavernDirector(cardID, id)
      // A poll started before a settings change must not restore the previous grant or plan.
      if (state === previous && !saving) display(next)
    } catch (e) {
      if (!dialog.open || state !== previous || saving) return
      status.textContent = ""
      const retry = button(tr("重试"))
      retry.onclick = () => {
        problem.replaceChildren()
        void read()
      }
      problem.replaceChildren(tavernError(e), " ", retry)
    }
  }

  async function persist(write: () => Promise<DirectorState>, format?: "codes-only") {
    if (!dialog.open || !state || saving) return
    const previous = state
    saving = true
    window.clearTimeout(timer)
    problem.replaceChildren()
    controls()
    try {
      display(await write())
      await saved()
    } catch (e) {
      problem.textContent = tavernError(e, format)
      const code = e instanceof Error ? e.message : String(e)
      const changed =
        /^tavern\/director-pack-(prompts|state)-(stale|unavailable)$/.test(code) ||
        (format === "codes-only" && code === "tavern/director-protected")
      if (changed && dialog.open) display(await service.TavernDirector(cardID, id).catch(() => previous))
      else if (state === previous) display(previous)
    } finally {
      saving = false
      controls()
    }
  }

  function update() {
    const previous = state!
    const disabling = previous.enabled && !auto.checked
    if (!disabling && !every.reportValidity()) {
      auto.checked = previous.enabled
      return
    }
    void persist(() =>
      service.TavernSetDirector(cardID, id, auto.checked, disabling ? previous.every : every.valueAsNumber),
    )
  }

  auto.onchange = save.onclick = update
  run.onclick = async () => {
    problem.replaceChildren()
    const previous = state
    const call = service.TavernRunDirector(cardID, id, channel)
    let stopped: Promise<void> | undefined
    cancel = () => {
      stop.disabled = true
      stopped ??= Promise.resolve(call.cancel())
    }
    controls()
    try {
      const next = await call
      if (!stopped && !saving && state === previous) display(next)
    } catch (e) {
      if (!dialog.open) return
      if (stopped) await stopped
      if (!dialog.open || saving || state !== previous) return
      await read()
      if (!stopped && tavernError(e) !== failure.textContent && !problem.textContent)
        problem.textContent = tavernError(e)
    } finally {
      cancel = undefined
      stop.disabled = false
      controls()
      if (stopped && !state?.running) status.textContent = tr("已停止生成")
    }
  }
  stop.onclick = () => cancel?.()
  dialog.addEventListener("close", () => {
    window.clearTimeout(timer)
    permissions.close()
    cancel?.()
  })
  dialog.classList.add("tavern-director")
  dialog.append(
    el(
      "p",
      "muted",
      tr(
        "手动和自动导演都会额外调用模型，可能产生费用。模型会收到主持角色设定、当前人设、当前分支最近 12 条可见消息、会话变量、群成员与世界书条目目录，以及仍有效的私密笔记。如有剧情，还会发送剧情设定、当前进度、章节目标和已解锁结局的标识。",
      ),
    ),
    packStoryNotice(),
    el(
      "strong",
      "",
      channel.model && channel.endpoint
        ? tr("导演模型 · {0}", maskSecrets(channel.model))
        : tr("手动生成前，请在「模型连接」中填写模型名称和地址。"),
    ),
    row(toggle, label, save),
    ...permissions.sections,
    row(run, stop, status),
    problem,
    failure,
    story,
    events,
    secrets,
    result,
  )
  controls()
  status.textContent = tr("正在加载…")
  dialog.showModal()
  void read()
}
