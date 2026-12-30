import { tr, locale } from "../i18n"
import { BookOpenText, ChartColumn, GitBranch, Search, Send, Square } from "lucide"
import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type {
  Character,
  Chat,
  PersonaLibrary,
  Summary,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import type { Tool } from "../shell"
import { button, el, errorText, markdown, modal, notify } from "../ui"
import { field, row } from "./common"
import { tavernAction as action, tavernError } from "./tavernError"
import { live2d } from "./live2d"
import { stageLine } from "./live2dStage"
import { ReadAloud } from "./speechRead"
import { api } from "../api"
import { branches, editCard } from "./tavernEditor"
import { migrateTavern, worldBooks } from "./tavernMigration"
import { maskSecrets } from "../privacy"
import { proposeLine, writeNarration } from "./tavernActions"
import { editPrompts, editPersonaLibrary } from "./tavernPrompts"
import { searchTavern } from "./tavernSearch"
import { showRecent } from "./tavernRecent"
import { showUsage } from "./tavernUsage"
import { showDirector } from "./tavernDirector"
import { showRemember } from "./tavernRemember"
import { showRolls } from "./tavernRolls"
import { showState } from "./tavernState"
import { scriptListener, type ScriptPreview } from "./tavernScriptListener"
import { showScripts } from "./tavernScripts"
import { scriptLibrary } from "./tavernScriptLibrary"
import { packLibrary } from "./tavernPacks"
import { packCard } from "./tavernPackCard"
import { cardDrafts } from "./tavernCardDraft"
import { packDraft } from "./tavernPackDraft"
import { showBindings } from "./tavernBindings"
import { showTree } from "./tavernTree"
import { confirmShelfDeletion } from "./tavernDelete"
import { importTavernDeepSeek } from "./tavernDeepSeek"
import { editGroup, groupSpeakers } from "./tavernGroup"
import { modelChannels, startTurn } from "./tavernTurn"
import "./tavern.css"

function bubble(name: string, content: string, mine = false) {
  const item = el("article", "tavern-bubble" + (mine ? " mine" : ""))
  item.append(el("strong", "", maskSecrets(name)), markdown(maskSecrets(content)))
  return item
}

export const tavern: Tool = {
  id: "tavern",
  get label() {
    return tr("酒馆")
  },
  icon: BookOpenText,
  mount(root) {
    const reading = api.hasSystemVoice ? new ReadAloud("system") : undefined
    let characters: Character[] = []
    let character: Character | undefined
    let chat: Chat | undefined
    let cancel: (() => void) | undefined
    let loadID = 0
    let disposed = false
    let popup: HTMLDialogElement | undefined

    function dialog(title: string) {
      const current = (popup = modal(title))
      current.addEventListener("close", () => {
        if (popup === current) popup = undefined
      })
      return current
    }

    const library = el("fieldset", "tavern-library")
    const cards = el("select")
    cards.setAttribute("aria-label", tr("选择角色"))
    const sessions = el("select")
    sessions.setAttribute("aria-label", tr("选择酒馆对话"))
    const search = button(tr("在对话里搜索"), Search, "tavern-search-open")
    const tree = button(tr("分支树"), GitBranch, "tavern-tree-open")
    const usage = button(tr("会话用量"), ChartColumn, "tavern-usage-open")
    const sessionPicker = row(sessions, search, tree, usage)
    usage.onclick = () => {
      if (!character || !chat || library.disabled || cancel || disposed) return
      showUsage(dialog(tr("会话用量")), character.card.id, chat.id)
    }
    function jump(target: number) {
      const node = transcript.querySelector<HTMLElement>(`[data-node="${target}"]`)!
      node.classList.add("tavern-jump")
      node.tabIndex = -1
      node.focus({ preventScroll: true })
      node.scrollIntoView({ block: "center", inline: "nearest" })
      window.setTimeout(() => node.classList.remove("tavern-jump"), 1800)
    }
    tree.onclick = () => {
      if (!character || !chat || library.disabled || cancel || disposed) return
      const load = loadID
      const view = dialog(tr("分支树"))
      showTree(
        view,
        character.card.id,
        chat.id,
        () => !disposed && !cancel && popup === view && loadID === load,
        (target, op) =>
          op !== "select"
            ? change(target, op, "")
            : mutate(async (owner, id) => {
                const next = await service.TavernChange(owner, id, target, "select", "")
                const index = next.branches?.findIndex(b => b.node === target) ?? -1
                if (next.id !== id || index < 0 || !next.messages?.[index])
                  throw new Error("tavern/unknown-branch")
                return next
              }),
        jump,
      )
    }
    search.onclick = () => {
      const owner = character
      const selected = chat
      const load = loadID
      if (!owner || !selected || cancel || disposed) return
      const view = dialog(tr("在对话里搜索"))
      searchTavern(
        view,
        owner.card.id,
        selected.id,
        () => !disposed && !cancel && popup === view && loadID === load,
        (next, target, scroll) => {
          if (disposed || cancel || loadID !== load || chat !== selected) return
          const offset = transcript.scrollTop
          chat = next
          draw()
          if (!scroll) {
            transcript.scrollTop = offset
            return
          }
          jump(target)
        },
      )
    }
    let stage: ReturnType<typeof live2d> | undefined
    const details = el("details", "tavern-notes")
    const persona = field(tr("你的名字"))
    function refreshPersona({ personas, defaultPersonaId }: PersonaLibrary) {
      const active = personas?.find(p => p.id === defaultPersonaId)
      persona.placeholder = active
        ? tr("默认人设 · {0}", maskSecrets(active.name) || tr("未命名人设"))
        : tr("你的名字")
    }
    const manage = action(tr("人设库"), () => editPersonaLibrary(dialog(tr("人设库")), refreshPersona))
    let undoToken = ""
    const error = el("p", "problem")
    const transcript = el("div", "tavern-log")
    transcript.setAttribute("role", "log")
    const channels = modelChannels()
    const message = el("textarea")
    message.placeholder = tr("输入台词或动作…")
    message.setAttribute("aria-label", tr("酒馆消息"))
    const sender = button(tr("发送"), Send, "primary")
    const stop = button(tr("停止生成"), Square)
    stop.hidden = true
    stop.onclick = () => cancel?.()
    const controls = el("section", "tool-card")
    const rules = el("p", "muted")
    rules.setAttribute("role", "status")
    const exportChat = (original: boolean) =>
      action(original ? tr("导出初始记录") : tr("导出当前分支"), async () => {
        if (character && chat && (await service.TavernExportChat(character.card.id, chat.id, original)))
          notify(tr("对话已导出"))
      })
    const exportCard = (original: boolean) =>
      action(original ? tr("导出角色原件") : tr("导出当前角色卡"), async () => {
        if (character && (await service.TavernExportCard(character.card.id, original))) notify(tr("角色卡已导出"))
      })
    function remove(room: boolean) {
      if (!character || library.disabled || cancel || disposed || (room && !chat)) return
      const selected = room && chat ? { id: chat.id, title: sessions.selectedOptions[0].text } : undefined
      const cardID = character.card.id
      confirmShelfDeletion(dialog(room ? tr("删除对话") : tr("删除角色")), character, selected, gone =>
        loadShelf(room ? cardID : undefined, undefined, gone),
      )
    }
    const deleteChat = action(tr("删除对话"), () => remove(true), "danger tavern-delete-chat")
    const deleteCharacter = action(tr("删除角色"), () => remove(false), "danger tavern-delete-character")
    async function refreshSavedChat(owner: Character, id: string) {
      const selected = chat
      if (disposed) return
      try {
        const updated = await service.TavernChat(owner.card.id, id)
        if (disposed) return
        if (owner !== character || chat?.id !== id) {
          updateSummary(owner, updated)
          return
        }
        if (chat !== selected) return
        const offset = transcript.scrollTop
        chat = updated
        draw()
        transcript.scrollTop = offset
      } catch {
        if (owner === character && chat === selected && !disposed)
          error.textContent = tr("设置已保存，暂时无法刷新消息。请重新打开对话。")
      }
    }
    const books = action(tr("世界书"), () => {
      const owner = character
      const id = chat?.id
      if (!owner || !id) return
      return worldBooks(dialog(tr("世界书")), owner.card.id, id, () => refreshSavedChat(owner, id))
    })
    function refreshBindingChat() {
      if (character && chat) return refreshSavedChat(character, chat.id)
      if (character && sessions.value) return open(sessions.value)
    }
    function packShelf(view: HTMLDialogElement) {
      const current = loadID
      return (shelf: Character[], id: string) => {
        if (disposed || popup !== view || current !== loadID) return
        // Opening a chat closes its dialog and clears the draft. Only refresh the picker here.
        listCharacters(shelf, character?.card.id ?? id)
      }
    }
    function bindings(kind: "character" | "chat") {
      if (!character || library.disabled || cancel || disposed || (kind === "chat" && !chat)) return
      const target = { kind, cardId: character.card.id, ...(kind === "chat" && { chatId: chat!.id }) }
      const title = kind === "chat" ? tr("对话玩法包") : tr("角色玩法包")
      const view = dialog(title)
      showBindings(view, target, refreshBindingChat, packShelf(view))
    }
    const prompts = action(tr("预设与人设"), () => {
      const owner = character
      const id = chat?.id
      if (!owner || !id) return
      return editPrompts(
        dialog(tr("预设与人设")),
        owner.card.id,
        id,
        () => refreshSavedChat(owner, id),
        refreshPersona,
      )
    })
    function groupEditor(create: boolean) {
      const owner = character
      const selected = create ? undefined : chat
      if (!owner || cancel || disposed) return
      const view = dialog(create ? tr("新建群聊") : tr("群聊设置"))
      editGroup(view, owner, characters, selected?.group ?? undefined, async (group, greetings) => {
        const id = owner.card.id
        const saved = selected
          ? await service.TavernSetGroup(id, selected.id, group)
          : await service.TavernNewGroup(id, persona.value, group, greetings)
        if (disposed || !view.open || character !== owner) return
        if (!selected) await loadShelf(id, saved.id)
        else if (chat === selected) {
          chat = saved
          draw()
        }
      })
    }
    const speaker = el("select")
    speaker.setAttribute("aria-label", tr("本轮发言角色"))
    const configure = action(tr("群聊设置"), () => groupEditor(false))
    const groupBar = row(speaker, configure)
    const nextTurn = action(tr("下一轮"), () => generate(undefined, "next"))
    const undo = action(tr("撤销分支删除"), () => change(0, "undo", undoToken))
    const local = action(tr("只发台词"), async () => {
      if (!message.value.trim()) {
        message.focus()
        return
      }
      await appendLine(message.value)
    })
    const narrate = action(tr("旁白"), () => writeNarration(dialog(tr("插入旁白")), message.value, appendLine))
    const suggest = action(tr("代写"), () => {
      if (!character || !chat || chat.group) return
      const models = channels.read(chat, undefined, "", false)
      if (models) return proposeLine(dialog(tr("代写")), character.card.id, chat.id, models.main, message)
    })
    const director = button(tr("导演"), undefined, "tavern-director-open")
    director.onclick = () => {
      const owner = character
      const id = chat?.id
      if (!owner || !id || library.disabled || cancel || disposed) return
      showDirector(dialog(tr("导演")), owner.card.id, id, channels.director(), message, () =>
        refreshSavedChat(owner, id),
      )
    }
    const remember = button("", undefined, "tavern-remember-open")
    const rememberLabel = (count = 0) => (count ? tr("记忆提案 · 待确认 {0}", count) : tr("记忆提案"))
    remember.onclick = () => {
      const owner = character
      const selected = chat
      const load = loadID
      if (!owner || !selected || library.disabled || cancel || disposed) return
      showRemember(dialog(tr("记忆提案")), owner.card.id, selected.id, count => {
        if (disposed || load !== loadID || owner !== character || chat?.id !== selected.id || cancel) return
        if (count === undefined) return void refreshSavedChat(owner, selected.id)
        chat.rememberPending = count
        remember.textContent = rememberLabel(count)
      })
    }
    const rolls = button(tr("掷骰"), undefined, "tavern-rolls-open")
    rolls.onclick = () => {
      if (!character || !chat || library.disabled || cancel || disposed) return
      showRolls(dialog(tr("掷骰")), character.card.id, chat.id)
    }
    const listener = scriptListener((previous, next) => {
      if (disposed || chat !== previous) return
      const offset = transcript.scrollTop
      chat = next
      draw()
      transcript.scrollTop = offset
    }, openScripts)
    const scripts = button(tr("脚本"), undefined, "tavern-scripts-open")
    scripts.onclick = () => openScripts()
    function openScripts(preview?: ScriptPreview) {
      const owner = character
      const selected = chat
      if (!owner || !selected || library.disabled || cancel || disposed) return
      showScripts(
        dialog(tr("脚本")),
        owner.card.id,
        selected,
        message,
        listener,
        () => refreshSavedChat(owner, selected.id),
        preview,
      )
    }
    const state = button(tr("状态"), undefined, "tavern-state-open")
    state.onclick = () => {
      const owner = character
      const id = chat?.id
      if (!owner || !id || library.disabled || cancel || disposed) return
      showState(dialog(tr("状态")), owner.card.id, id, () => refreshSavedChat(owner, id))
    }
    const chatPacks = action(tr("对话玩法包"), () => bindings("chat"), "tavern-bindings-chat")
    const more = row(local, narrate, suggest, state, director, remember, rolls, scripts, chatPacks, undo)
    controls.append(rules, groupBar, listener.banner, message, row(sender, nextTurn, stop, books, prompts), more)
    const begin = action(
      tr("新建对话"),
      async () => {
        if (!character) return
        const selected = character
        const created = await service.TavernNewChat(selected.card.id, persona.value)
        await loadShelf(selected.card.id, created.id)
      },
      "primary",
    )
    const importChat = action(tr("导入 JSONL"), async () => {
      if (!character) return
      const selected = character
      const imported = await service.TavernImportChat(selected.card.id)
      if (imported) await loadShelf(selected.card.id, imported.id)
    })
    const settings = row(
      persona,
      manage,
      begin,
      action(tr("角色玩法包"), () => bindings("character"), "tavern-bindings-character"),
      action(tr("新建群聊"), () => groupEditor(true)),
      importChat,
    )
    const recent = action(
      tr("最近对话"),
      () => {
        if (disposed || cancel || library.disabled) return
        const view = dialog(tr("最近对话"))
        const current = loadID
        showRecent(
          view,
          !!message.value,
          item => item.cardId === character?.card.id && item.chatId === chat?.id,
          async ({ cardId, chatId }) => {
            const loaded = await service.TavernChat(cardId, chatId)
            if (!view.open || disposed || current !== loadID) return
            if (
              loaded.id !== chatId ||
              !characters.some(c => c.card.id === cardId && c.chats?.some(s => s.id === chatId))
            )
              throw new Error("tavern/chat-not-found")
            cards.value = cardId
            await selectCharacter(loaded)
          },
        )
      },
      "tavern-recent-open",
    )
    library.append(
      row(
        cards,
        recent,
        action(tr("新建角色"), () => editCard(dialog(tr("新建角色卡")), card => void loadShelf(card.id))),
        action(tr("导入角色卡"), async () => {
          const card = await service.TavernImportCard()
          if (card) await loadShelf(card.id)
        }),
        action(
          tr("导入 DeepSeek 对话"),
          () => {
            if (disposed || cancel || library.disabled) return
            const view = dialog(tr("导入 DeepSeek 对话"))
            importTavernDeepSeek(view, (shelf, cardID, loaded) => {
              if (!disposed && popup === view) void showShelf(shelf, cardID, loaded)
            })
          },
          "tavern-deepseek-launch",
        ),
        action(tr("迁移旧版酒馆"), () => migrateTavern(dialog(tr("迁移旧版酒馆")), () => loadShelf())),
        action(
          tr("全局脚本库"),
          () => {
            listener.stop()
            scriptLibrary(dialog(tr("全局脚本库")))
          },
          "tavern-script-library-open",
        ),
        action(
          tr("玩法包"),
          () => {
            const view = dialog(tr("玩法包"))
            const current = loadID
            packLibrary(view, packShelf(view), refreshBindingChat)
            view.addEventListener("close", () => {
              if (!disposed && current === loadID && !popup && !character && cards.value) void selectCharacter()
            })
          },
          "tavern-packs-open",
        ),
      ),
      details,
      settings,
      sessionPicker,
    )
    root.append(library, channels.root, error, transcript, controls)
    if (reading) controls.before(reading.root)

    function sessionLabel(summary: Summary, title?: string) {
      if (summary.groupTitle) return tr("群聊 · {0}", summary.groupTitle)
      if (title) return maskSecrets(title)
      return new Date(summary.updatedAt).toLocaleString(locale()) + " · " + summary.id.slice(0, 6)
    }

    function updateSummary(owner: Character, saved: Chat) {
      const list = owner.chats
      if (!list) return
      const index = list.findIndex(item => item.id === saved.id)
      if (index < 0) return
      const summary = list[index]
      if (saved.group) summary.groupTitle = saved.group.title
      if (saved.updatedAt !== undefined && summary.updatedAt !== saved.updatedAt) {
        summary.updatedAt = saved.updatedAt
        // Match the host's recency order even on ties or a changed device clock.
        list.sort((a, b) => b.updatedAt - a.updatedAt || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0))
      }
      if (character !== owner) return
      const option = sessions.options[index]
      option.text = sessionLabel(summary, saved.title)
      const next = list.indexOf(summary)
      if (index === next) return
      const selected = sessions.value
      option.remove()
      sessions.add(option, next)
      sessions.value = selected
    }

    function draw() {
      reading?.stop()
      listener.sync(chat)
      deleteChat.hidden = usage.hidden = tree.hidden = search.hidden = controls.hidden = !chat
      channels.root.hidden = !chat
      undo.hidden = !undoToken
      suggest.hidden = !!chat?.group
      groupBar.hidden = nextTurn.hidden = !chat?.group
      director.textContent = chat?.directorEnabled ? tr("导演 · 自动") : tr("导演")
      remember.textContent = rememberLabel(chat?.rememberPending)
      if (chat?.group) groupSpeakers(speaker, chat.group, characters)
      transcript.replaceChildren()
      if (!chat || !character) {
        stage?.cue("assistant")
        return
      }
      updateSummary(character, chat)
      const last = chat.messages?.at(-1)
      stage?.cue(last?.role === "user" ? "user" : "assistant", chat.branches?.at(-1)?.display ?? last?.content)
      const warnings = []
      if (chat.regexSkipped)
        warnings.push(tr("本次跳过了 {0} 条不兼容或超出处理限制的正则规则。", chat.regexSkipped))
      if (chat.packIssues?.length)
        warnings.push(
          tr("玩法包存档与当前绑定不匹配，已跳过受影响的世界书。错误码为 {0}。", chat.packIssues.join(", ")),
        )
      rules.hidden = !warnings.length
      rules.textContent = warnings.join(" ")
      for (const [index, item] of (chat.messages ?? []).entries()) {
        const mine = item.role === "user"
        const branch = chat.branches?.[index]
        const shown = stageLine(branch?.display ?? item.content).text
        const node = bubble(
          branch?.narrator
            ? branch.speaker || tr("旁白")
            : branch?.speaker || (mine ? chat.user : character.card.name),
          shown,
          mine,
        )
        if (branch) {
          node.dataset.node = String(branch.node)
          const read = item.role === "assistant" && !branch.narrator && shown.trim() ? reading?.button(shown) : undefined
          node.append(branches(dialog, branch, item, change, generate, read))
        }
        transcript.append(node)
      }
      for (const choice of chat.continuations ?? []) {
        transcript.append(
          action(tr("继续 · {0}", choice.label || choice.preview || tr("未命名分支")), () =>
            change(choice.node, "select", ""),
          ),
        )
      }
      transcript.scrollTop = transcript.scrollHeight
    }

    async function mutate(write: (owner: string, id: string) => Promise<Chat>, follow = false) {
      if (!character || !chat || disposed || cancel || library.disabled) return
      const selected = chat
      library.disabled = controls.inert = transcript.inert = true
      try {
        const next = await write(character.card.id, selected.id)
        if (disposed || chat !== selected) return
        const offset = transcript.scrollTop
        chat = follow ? await listener.deliver(character.card.id, selected, next) : next
        if (disposed) return
        draw()
        if (follow) message.value = ""
        else transcript.scrollTop = offset
      } catch (error) {
        if (follow) listener.stop()
        throw error
      } finally {
        library.disabled = controls.inert = transcript.inert = false
      }
    }

    function appendLine(text: string, name?: string | null) {
      return mutate(
        (owner, id) =>
          name === undefined
            ? service.TavernSendOnly(owner, id, text)
            : service.TavernNarrate(owner, id, text, name),
        true,
      )
    }

    function change(target: number, operation: string, text: string) {
      return mutate(async (owner, id) => {
        if (operation === "hide" || operation === "restore") {
          const next = await service.TavernSetHidden(owner, id, target, operation === "hide")
          undoToken = next.undoToken ?? ""
          return next
        }
        if (operation === "delete") return service.TavernDeleteMessage(owner, id, target)
        if (operation === "deleteFrom") {
          const result = await service.TavernDeleteFrom(owner, id, target)
          undoToken = result.token
          return result.chat
        }
        if (operation === "undo") {
          const restored = await service.TavernUndoDeleteFrom(owner, id, text)
          undoToken = restored.undoToken ?? ""
          return restored
        }
        return service.TavernChange(owner, id, target, operation, text)
      })
    }

    function setReadOnly(value: boolean) {
      controls.inert = transcript.inert = value
      for (const item of [sender, search, tree, usage, deleteChat, deleteCharacter]) item.disabled = value
    }

    async function open(id: string, ready?: Chat) {
      popup?.close()
      const current = ++loadID
      chat = undefined
      undoToken = ""
      setReadOnly(false)
      message.value = error.textContent = ""
      draw()
      if (!id || !character) return
      try {
        const loaded = ready ?? (await service.TavernChat(character.card.id, id))
        if (current !== loadID || disposed) return
        chat = loaded
        undoToken = loaded.undoToken ?? ""
        draw()
      } catch (e) {
        if (current !== loadID || disposed) return
        error.textContent = tavernError(e)
        const code = e instanceof Error ? e.message : String(e)
        if (code === "tavern/pack-invalid") {
          // A broken display rule can prevent opening the transcript and its controls.
          const target = { kind: "chat", cardId: character.card.id, chatId: id }
          const recover = button(tr("对话玩法包"), undefined, "tavern-bindings-recover")
          recover.onclick = () => {
            if (current !== loadID || disposed) return
            const view = dialog(tr("对话玩法包"))
            showBindings(view, target, refreshBindingChat, packShelf(view))
          }
          error.append(" ", recover)
        }
      }
    }

    function selectCharacter(target?: string | Chat) {
      const chatID = typeof target === "string" ? target : target?.id
      const previous = character?.card.id
      character = characters.find(c => c.card.id === cards.value)
      if (previous !== character?.card.id) {
        channels.resetHelper()
        stage?.dispose()
        stage?.element.remove()
        stage = character && import.meta.env.MODE !== "ohos" ? live2d(character.card.id) : undefined
        if (stage) library.after(stage.element)
      }
      showCard(chatID)
      return open(sessions.value, typeof target === "object" ? target : undefined)
    }

    function showCard(chatID?: string) {
      settings.hidden = details.hidden = !character
      if (!character) details.replaceChildren()
      sessions.replaceChildren()
      sessionPicker.hidden = !character?.chats?.length
      if (character) {
        const card = character.card
        const note = [
          card.description,
          card.personality,
          card.scenario,
          card.system_prompt,
          card.mes_example,
          card.post_history_instructions,
        ]
          .filter(Boolean)
          .join("\n\n")
        details.replaceChildren(
          el("summary", "", tr("{0} · 角色设定", maskSecrets(card.name))),
          el("p", "muted", maskSecrets(note)),
          row(
            action(tr("编辑角色卡"), () =>
              editCard(dialog(tr("编辑角色卡")), () => void loadShelf(card.id, chat?.id), card),
            ),
            action(
              tr("角色草稿"),
              () => {
                if (disposed || library.disabled || cancel || character?.card.id !== card.id) return
                const view = dialog(tr("角色草稿"))
                cardDrafts(view, card.id, shelf => {
                  if (disposed || popup !== view || character?.card.id !== card.id) return
                  const updated = shelf.find(entry => entry.card.id === card.id)
                  if (!updated) return
                  listCharacters(shelf, card.id)
                  character = updated
                  showCard(chat?.id)
                  if (chat) void refreshSavedChat(updated, chat.id)
                })
              },
              "tavern-card-drafts-open",
            ),
            exportCard(false),
            exportCard(true),
            action(
              tr("导出带玩法包的角色卡"),
              () => {
                if (disposed || library.disabled || cancel || character?.card.id !== card.id) return
                packCard(dialog(tr("导出带玩法包的角色卡")), card, chat)
              },
              "tavern-pack-card-open",
            ),
            action(
              tr("作者草稿与玩法包导出"),
              () => {
                const view = dialog(tr("作者草稿与玩法包导出"))
                packDraft(view, card, packShelf(view))
              },
              "tavern-pack-draft-open",
            ),
            deleteCharacter,
          ),
        )
        for (const s of character.chats ?? []) sessions.add(new Option(sessionLabel(s), s.id))
        if (chatID) sessions.value = chatID
        if (character.chats?.length) {
          details.append(
            row(exportChat(false), exportChat(true), deleteChat),
            el(
              "div",
              "muted",
              tr("初始记录和当前分支都可能包含原始模型请求、提示词和隐藏值。分享前请检查原文件。"),
            ),
            el("small", "muted", tr("当前分支导出为 JSONL，包含候选消息。其他分支的后续记录需要切换后另行导出。")),
          )
        }
      }
    }

    function listCharacters(shelf: Character[], cardID?: string) {
      characters = shelf
      cards.replaceChildren()
      for (const entry of characters) cards.add(new Option(maskSecrets(entry.card.name), entry.card.id))
      if (cardID && characters.some(c => c.card.id === cardID)) cards.value = cardID
      if (!characters.length) cards.add(new Option(tr("导入 JSON / PNG / CHARX 角色卡，或新建角色"), ""))
    }

    function showShelf(shelf: Character[], cardID?: string, target?: string | Chat) {
      listCharacters(shelf, cardID)
      return selectCharacter(target)
    }

    async function loadShelf(cardID?: string, chatID?: string, gone?: (shelf: Character[]) => boolean) {
      const current = ++loadID
      let blocked = false
      library.disabled = true
      if (gone) controls.inert = transcript.inert = true
      try {
        const shelf = (await service.TavernShelf()) ?? []
        if (current !== loadID || disposed) return
        if (gone && !gone(shelf)) throw new Error("tavern/delete-unconfirmed")
        await showShelf(shelf, cardID, chatID)
      } catch (e) {
        if (current !== loadID || disposed) return
        if (gone) {
          // The deletion already ran. Retry the read only, keeping the stale shelf read-only.
          blocked = true
          error.replaceChildren(
            tr("暂时无法核对删除结果，请刷新酒馆列表。"),
            " ",
            action(tr("刷新"), () => loadShelf(cardID, chatID, gone)),
          )
        } else error.textContent = tavernError(e)
      } finally {
        library.disabled = blocked
      }
    }
    cards.onchange = () => void selectCharacter()
    sessions.onchange = () => void open(sessions.value)

    async function generate(target?: number, mode?: "next" | "continue") {
      const next = mode === "next"
      if (!character || !chat || cancel || disposed || sender.disabled || library.disabled) return
      const selected = chat
      const owner = character.card
      const text = next ? "" : message.value
      if (!target && !next && !text.trim()) return
      if (next && !speaker.value && selected.group?.activation === "manual") {
        speaker.focus()
        error.textContent = tr("手动模式下，请点名一位角色再继续。")
        return
      }
      const models = channels.read(selected, target, speaker.value)
      if (!models) return
      reading?.stop()
      if (target) {
        const index = selected.branches!.findIndex(branch => branch.node === target)
        for (const node of [...transcript.children].slice(index)) node.remove()
      } else {
        for (const button of transcript.querySelectorAll(":scope > button")) button.remove()
        if (text) transcript.append(bubble(selected.user, text, true))
      }
      stage?.cue("thinking")
      transcript.inert = true
      sender.hidden = prompts.disabled = books.disabled = library.disabled = message.readOnly = true
      more.inert = groupBar.inert = nextTurn.hidden = channels.root.inert = true
      stop.hidden = false
      error.textContent = ""
      delete selected.scriptReply
      delete selected.scriptSent
      const groupListener = target ? undefined : listener.groupTurn(selected)
      const turn = startTurn(
        transcript,
        owner,
        selected,
        target,
        text,
        speaker.value,
        models,
        mode === "continue",
        groupListener?.id,
      )
      let stopped: Promise<void> | undefined
      cancel = () => {
        if (groupListener) listener.stop()
        stopped ??= Promise.resolve(turn.call.cancel())
      }
      try {
        const saved = await turn.call
        stop.hidden = true
        if (disposed || chat !== selected) return
        chat =
          "results" in saved ? groupListener!.finish(saved) : await listener.deliver(owner.id, selected, saved)
        if (!target && !next) message.value = ""
        if (
          selected.group &&
          !target &&
          (chat.messages?.length ?? 0) === (selected.messages?.length ?? 0) + (text ? 1 : 0)
        ) {
          error.textContent =
            selected.group.activation === "director" && !speaker.value
              ? tr("没有可用的选角建议，请运行导演或手动点名后点击「下一轮」。")
              : tr("本轮没有角色接话，可点名后点击「下一轮」。")
        }
      } catch (e) {
        listener.stop()
        const reason = errorText(e)
        error.textContent = stopped
          ? tr("已停止生成")
          : reason.includes("tavern/prompt-budget")
            ? tr("固定提示词超出预设的上下文预算。请缩短提示词或更换预设。")
            : tavernError(e)
        if (selected.group && !disposed) {
          // Wails rejects the call before the native cancellation request completes.
          if (stopped) await stopped
          const reload = async () => {
            const updated = await service.TavernChat(owner.id, selected.id)
            if (disposed || chat !== selected) return
            chat = updated
            if (!next && turn.saved(updated)) message.value = ""
            setReadOnly(false)
            return true
          }
          try {
            await reload()
          } catch {
            setReadOnly(true)
            error.append(
              " ",
              tr("暂时无法核对群聊记录，请刷新后再发送。"),
              action(tr("刷新"), async () => {
                if (await reload()) {
                  error.textContent = ""
                  draw()
                }
              }),
            )
          }
        }
      } finally {
        turn.off()
        cancel = undefined
        transcript.inert = sender.disabled
        sender.hidden = prompts.disabled = books.disabled = library.disabled = message.readOnly = false
        more.inert = groupBar.inert = channels.root.inert = false
        stop.hidden = true
        if (!disposed) {
          draw()
          message.focus()
        }
      }
    }
    sender.onclick = () => generate()
    message.onkeydown = e => {
      if (e.key === "Enter" && !e.isComposing && !e.shiftKey) {
        e.preventDefault()
        sender.click()
      }
    }
    draw()
    void service
      .TavernPersonas()
      .then(refreshPersona)
      .catch(e => {
        if (!disposed) error.textContent = tavernError(e)
      })
    void loadShelf()
    return () => {
      disposed = true
      reading?.stop()
      listener.dispose()
      stage?.dispose()
      popup?.close()
      cancel?.()
      channels.clear()
    }
  },
}
