import { Events } from "@wailsio/runtime"
import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Card, Channel, Chat } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { requestID } from "../requestID"
import { el } from "../ui"
import { field, row } from "./common"

function provider(address: string, name: string, credential: string) {
  const endpoint = field(address, "url")
  const model = field(name)
  const key = field(credential, "password")
  key.autocomplete = "new-password"
  const clear = () => {
    key.value = ""
  }
  endpoint.oninput = clear
  return {
    row: row(endpoint, model, key),
    clear,
    endpoint,
    model,
    read: () => ({
      endpoint: endpoint.value.trim(),
      model: model.value.trim(),
      key: key.value.trim(),
    }),
  }
}

export function modelChannels() {
  const main = provider(tr("OpenAI 兼容地址"), tr("模型名称"), tr("API 密钥（可选）"))
  const helper = provider(tr("辅助模型地址"), tr("辅助模型名称"), tr("辅助模型密钥（可选）"))
  const helperBox = el("div", "tavern-helper")
  helperBox.append(
    el("small", "", tr("辅助模型名称留空时使用主模型。另选模型时请单独填写地址和密钥。")),
    helper.row,
    el("small", "", tr("导演也使用辅助模型。切换角色时会清空辅助连接。")),
  )
  const channel = el("details", "tavern-channel tool-card")
  channel.open = true
  channel.append(
    el("summary", "", tr("模型连接")),
    main.row,
    helperBox,
    el(
      "p",
      "muted",
      tr(
        "支持 HTTPS 和本机 HTTP，可填完整 /chat/completions 地址。发送时，模型服务会收到角色设定、人设、预设提示词、命中的世界书内容、可见历史和本次输入。离开本页即清除密钥。",
      ),
    ),
  )
  return {
    root: channel,
    director: () => (helper.model.value.trim() ? helper : main).read(),
    resetHelper() {
      helper.endpoint.value = helper.model.value = ""
      helper.clear()
    },
    clear() {
      main.clear()
      helper.clear()
    },
    read(chat: Chat, target: number | undefined, speaker: string, direct = chat.directorEnabled) {
      const named = target ? chat.branches?.find(b => b.node === target)?.speakerId : speaker
      const group = chat.group
      const candidates = (group?.members ?? []).filter(m =>
        named ? m.characterId === named : group?.activation !== "manual" && !m.muted,
      )
      const useHelper = !!helper.model.value.trim() && (direct || candidates.some(m => m.modelRole === "helper"))
      const useMain = !group || candidates.some(m => m.modelRole === "main" || !useHelper)
      const required = useMain ? [main.endpoint, main.model] : []
      if (useHelper) required.push(helper.endpoint)
      const missing = required.find(field => !field.value.trim())
      if (missing) {
        channel.open = true
        missing.focus()
        return
      }
      return {
        main: main.read(),
        helper: useHelper ? helper.read() : { endpoint: "", model: "", key: "" },
      }
    },
  }
}

interface GroupProgress {
  characterId: string
  name: string
  delta: string
  completed: number
  total: number
  userSaved: boolean
}

function pendingReply(log: HTMLElement, name: string) {
  const pending = el("p", "tavern-pending")
  pending.dataset.pending = tr("正在生成…")
  const bubble = el("article", "tavern-bubble")
  bubble.append(el("strong", "", name), pending)
  log.append(bubble)
  return pending
}

export function startTurn(
  log: HTMLElement,
  card: Card,
  chat: Chat,
  target: number | undefined,
  text: string,
  speaker: string,
  { main, helper }: { main: Channel; helper: Channel },
  continuing: boolean,
  listenerID?: string,
) {
  const request = requestID()
  const batch = !!chat.group && !target
  const index = chat.branches?.findIndex(branch => branch.node === target) ?? -1
  const original = chat.branches?.[index]
  const status = el("p", "muted", tr("正在生成…"))
  if (batch) log.append(status)
  let pending = batch ? undefined : pendingReply(log, original?.speaker || card.name)
  if (continuing && pending) pending.textContent = chat.messages?.[index]?.content ?? ""
  let actor = ""
  let userSaved = false
  log.scrollTop = log.scrollHeight

  const off = Events.On("tavern:" + request, ({ data }) => {
    const follow = log.scrollHeight - log.scrollTop - log.clientHeight < 30
    if (batch) {
      const progress = data as GroupProgress
      if (progress.userSaved) userSaved = true
      if (progress.characterId && actor !== progress.characterId) {
        actor = progress.characterId
        pending = pendingReply(log, progress.name)
      }
      if (progress.delta) pending?.append(progress.delta)
      if (progress.total) status.textContent = tr("本轮已完成 {0}/{1}", progress.completed, progress.total)
    } else pending!.append(String(data))
    if (follow) log.scrollTop = log.scrollHeight
  })
  function send() {
    if (continuing && target) return service.TavernContinueReply(card.id, chat.id, target, request, main, helper)
    if (chat.group) {
      if (target) return service.TavernGroupRegenerate(card.id, chat.id, target, request, main, helper)
      if (listenerID)
        return service.TavernGroupSendWithListener(
          card.id,
          chat.id,
          text,
          speaker,
          request,
          listenerID,
          main,
          helper,
        )
      return service.TavernGroupSend(card.id, chat.id, text, speaker, request, main, helper)
    }
    return target
      ? service.TavernRegenerate(card.id, chat.id, target, request, main, helper)
      : service.TavernSend(card.id, chat.id, text, request, main, helper)
  }
  return {
    call: send(),
    off,
    // The native host may commit the line before cancellation reaches the event listener.
    saved(next: Chat) {
      return batch && (userSaved || next.messages?.[chat.messages?.length ?? 0]?.role === "user")
    },
  }
}
