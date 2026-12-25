import { tr, locale } from "../i18n"
import { Events } from "@wailsio/runtime"
import { BookOpenText, Search, Send, Square } from "lucide"
import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Character, Chat } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { requestID } from "../requestID"
import type { Tool } from "../shell"
import { button, el, errorText, markdown, modal, notify } from "../ui"
import { field, row } from "./common"
import { tavernAction as action, tavernError } from "./tavernError"
import { live2d } from "./live2d"
import { stageLine } from "./live2dStage"
import { branches, editCard } from "./tavernEditor"
import { migrateTavern, worldBooks } from "./tavernMigration"
import { editPrompts } from "./tavernPrompts"
import { searchTavern } from "./tavernSearch"
import "./tavern.css"

function bubble(name: string, content: string, mine = false) {
  const item = el("article", "tavern-bubble" + (mine ? " mine" : ""))
  item.append(el("strong", "", name), markdown(content))
  return item
}

export const tavern: Tool = {
  id: "tavern",
  get label() {
    return tr("酒馆")
  },
  icon: BookOpenText,
  mount(root) {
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
    const sessionPicker = row(sessions, search)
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
          const node = transcript.querySelector<HTMLElement>(`[data-node="${target}"]`)!
          node.classList.add("tavern-jump")
          node.tabIndex = -1
          node.focus({ preventScroll: true })
          node.scrollIntoView({ block: "center", inline: "nearest" })
          window.setTimeout(() => node.classList.remove("tavern-jump"), 1800)
        },
      )
    }
    let stage: ReturnType<typeof live2d> | undefined
    const details = el("details", "tavern-notes")
    const persona = field(tr("你的名字"), "text", "User")
    const error = el("p", "problem")
    const transcript = el("div", "tavern-log")
    transcript.setAttribute("role", "log")
    const model = field(tr("模型名称"))
    const endpoint = field(tr("OpenAI 兼容地址"), "url")
    const key = field(tr("API 密钥（可选）"), "password")
    key.autocomplete = "new-password"
    endpoint.oninput = () => {
      key.value = ""
    }
    const message = el("textarea")
    message.placeholder = tr("输入台词或动作…")
    message.setAttribute("aria-label", tr("酒馆消息"))
    const sender = button(tr("发送"), Send, "primary")
    const stop = button(tr("停止生成"), Square)
    stop.hidden = true
    stop.onclick = () => cancel?.()
    const channel = el("details", "tavern-channel tool-card")
    channel.open = true
    channel.append(
      el("summary", "", tr("模型连接")),
      row(endpoint, model, key),
      el(
        "p",
        "muted",
        tr(
          "支持 HTTPS 和本机 HTTP，可填完整 /chat/completions 地址。发送时，模型服务会收到角色设定、人设、预设提示词、命中的世界书内容、可见历史和本次输入。离开本页即清除密钥。",
        ),
      ),
    )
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
    const books = action(tr("世界书"), () => {
      if (character && chat) return worldBooks(dialog(tr("世界书")), character.card.id, chat.id)
    })
    const prompts = action(tr("预设与人设"), () => {
      const selected = chat
      if (!character || !selected) return
      const cardID = character.card.id
      return editPrompts(dialog(tr("预设与人设")), cardID, selected.id, async () => {
        if (chat !== selected || disposed) return
        try {
          const updated = await service.TavernChat(cardID, selected.id)
          if (chat !== selected || disposed) return
          const offset = transcript.scrollTop
          chat = updated
          draw()
          transcript.scrollTop = offset
        } catch {
          if (chat === selected && !disposed)
            error.textContent = tr("设置已保存，暂时无法刷新消息。请重新打开对话。")
        }
      })
    })
    controls.append(rules, message, row(sender, stop, books, prompts))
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
    const settings = row(persona, begin, importChat)
    library.append(
      row(
        cards,
        action(tr("新建角色"), () => editCard(dialog(tr("新建角色卡")), card => void loadShelf(card.id))),
        action(tr("导入角色卡"), async () => {
          const card = await service.TavernImportCard()
          if (card) await loadShelf(card.id)
        }),
        action(tr("迁移旧版酒馆"), () => migrateTavern(dialog(tr("迁移旧版酒馆")), () => loadShelf())),
      ),
      details,
      settings,
      sessionPicker,
    )
    root.append(library, channel, error, transcript, controls)

    function draw() {
      search.hidden = controls.hidden = !chat
      channel.hidden = !chat
      transcript.replaceChildren()
      if (!chat || !character) {
        stage?.cue("assistant")
        return
      }
      const last = chat.messages?.at(-1)
      stage?.cue(last?.role === "user" ? "user" : "assistant", chat.branches?.at(-1)?.display ?? last?.content)
      rules.hidden = !chat.regexSkipped
      rules.textContent = chat.regexSkipped
        ? tr("本次跳过了 {0} 条不兼容或超出处理限制的正则规则。", chat.regexSkipped)
        : ""
      if (chat.title) sessions.selectedOptions[0].text = chat.title
      for (const [index, item] of (chat.messages ?? []).entries()) {
        const mine = item.role === "user"
        const branch = chat.branches?.[index]
        const node = bubble(
          branch?.speaker || (mine ? chat.user : character.card.name),
          stageLine(branch?.display ?? item.content).text,
          mine,
        )
        if (branch) {
          node.dataset.node = String(branch.node)
          node.append(branches(dialog, branch, item, change, generate))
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

    async function change(target: number, operation: string, text: string) {
      if (disposed || !character || !chat || cancel) return
      const current = loadID
      const next = await service.TavernChange(character.card.id, chat.id, target, operation, text)
      if (current !== loadID || disposed) return
      const offset = transcript.scrollTop
      chat = next
      draw()
      transcript.scrollTop = offset
    }

    async function open(id: string) {
      popup?.close()
      const current = ++loadID
      chat = undefined
      message.value = error.textContent = ""
      draw()
      if (!id || !character) return
      try {
        const loaded = await service.TavernChat(character.card.id, id)
        if (current !== loadID || disposed) return
        chat = loaded
        draw()
      } catch (e) {
        if (current === loadID) error.textContent = tavernError(e)
      }
    }

    function selectCharacter(chatID?: string) {
      const previous = character?.card.id
      character = characters.find(c => c.card.id === cards.value)
      if (previous !== character?.card.id) {
        stage?.dispose()
        stage?.element.remove()
        stage = character && import.meta.env.MODE !== "ohos" ? live2d(character.card.id) : undefined
        if (stage) library.after(stage.element)
      }
      settings.hidden = details.hidden = !character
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
          el("summary", "", tr("{0} · 角色设定", card.name)),
          el("p", "muted", note),
          row(
            action(tr("编辑角色卡"), () =>
              editCard(dialog(tr("编辑角色卡")), () => void loadShelf(card.id, chat?.id), card),
            ),
            exportCard(false),
            exportCard(true),
          ),
        )
        for (const s of character.chats ?? []) {
          sessions.add(new Option(new Date(s.updatedAt).toLocaleString(locale()) + " · " + s.id.slice(0, 6), s.id))
        }
        if (chatID) sessions.value = chatID
        if (character.chats?.length) {
          details.append(
            row(exportChat(false), exportChat(true)),
            el("small", "muted", tr("当前分支导出为 JSONL，包含候选消息。其他分支的后续记录需要切换后另行导出。")),
          )
        }
      }
      return open(sessions.value)
    }

    async function loadShelf(cardID?: string, chatID?: string) {
      const current = ++loadID
      library.disabled = true
      try {
        const shelf = await service.TavernShelf()
        if (current !== loadID || disposed) return
        characters = shelf ?? []
        cards.replaceChildren()
        for (const entry of characters) cards.add(new Option(entry.card.name, entry.card.id))
        if (cardID) cards.value = cardID
        if (!characters.length) cards.add(new Option(tr("导入 JSON / PNG / CHARX 角色卡，或新建角色"), ""))
        await selectCharacter(chatID)
      } catch (e) {
        error.textContent = tavernError(e)
      } finally {
        library.disabled = false
      }
    }
    cards.onchange = () => void selectCharacter()
    sessions.onchange = () => void open(sessions.value)

    async function generate(target?: number) {
      if (!character || !chat || cancel || (!target && !message.value.trim())) return
      if (!endpoint.value.trim() || !model.value.trim()) {
        channel.open = true
        const missing = !endpoint.value.trim() ? endpoint : model
        missing.focus()
        return
      }
      const text = message.value
      const request = requestID()
      const pending = el("p", "tavern-pending")
      pending.dataset.pending = tr("正在生成…")
      const reply = el("article", "tavern-bubble")
      reply.append(el("strong", "", character.card.name), pending)
      if (target) {
        const index = chat.branches!.findIndex(branch => branch.node === target)
        for (const node of [...transcript.children].slice(index)) node.remove()
      } else {
        for (const button of transcript.querySelectorAll(":scope > button")) button.remove()
        transcript.append(bubble(chat.user, text, true))
      }
      transcript.append(reply)
      stage?.cue("thinking")
      transcript.inert = true
      transcript.scrollTop = transcript.scrollHeight
      sender.hidden = prompts.disabled = books.disabled = library.disabled = message.readOnly = true
      stop.hidden = false
      error.textContent = ""
      const off = Events.On("tavern:" + request, ({ data }) => {
        const follow = transcript.scrollHeight - transcript.scrollTop - transcript.clientHeight < 30
        pending.append(String(data))
        if (follow) transcript.scrollTop = transcript.scrollHeight
      })
      const provider = { endpoint: endpoint.value.trim(), model: model.value.trim(), key: key.value.trim() }
      const call = target
        ? service.TavernRegenerate(character.card.id, chat.id, target, request, provider)
        : service.TavernSend(character.card.id, chat.id, text, request, provider)
      let stopped = false
      cancel = () => {
        stopped = true
        void call.cancel()
      }
      try {
        chat = await call
        if (!target) message.value = ""
        sessions.selectedOptions[0].text = new Date().toLocaleString(locale()) + " · " + chat.id.slice(0, 6)
      } catch (e) {
        const reason = errorText(e)
        error.textContent = stopped
          ? tr("已停止生成")
          : reason.includes("tavern/prompt-budget")
            ? tr("固定提示词超出预设的上下文预算。请缩短提示词或更换预设。")
            : tavernError(e)
      } finally {
        off()
        cancel = undefined
        transcript.inert = false
        sender.hidden = prompts.disabled = books.disabled = library.disabled = message.readOnly = false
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
    void loadShelf()
    return () => {
      disposed = true
      stage?.dispose()
      popup?.close()
      cancel?.()
      key.value = ""
    }
  },
}
