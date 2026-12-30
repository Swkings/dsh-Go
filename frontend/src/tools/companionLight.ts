import { Events } from "@wailsio/runtime"
import { Companion } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { requestID } from "../requestID"
import { button, el, modal } from "../ui"
import { field, row } from "./common"
import "./companion.css"
import "./agents.css"

interface Line {
  role: string
  text: string
}
interface State {
  revision: string
  api: string
  baseURL: string
  model: string
  hasKey: boolean
  lines: Line[]
  draft: string
}

const errors = translatedLabels({
  invalid: "请检查 API、服务地址、模型和消息内容。",
  "no-key": "请先在模型设置中保存 API 密钥。",
  "bad-key": "模型服务拒绝了密钥，请重新填写。",
  "no-model": "找不到此模型，请检查模型名称。",
  "no-credit": "模型服务余额不足。",
  busy: "伙伴正在回复，请稍后再试。",
  network: "连接模型服务失败，请检查网络和地址。",
  server: "模型服务不可用。",
  changed: "本机伙伴记录已更改，请先保留草稿再重新读取。",
  storage: "无法读写本机伙伴记录，请检查安全存储。",
  empty: "模型没有返回可显示的内容。",
})

function bubble({ role, text }: Line) {
  const item = el("section", role === "user" ? "agent-message user" : "agent-message")
  const body = el("p", "memory-text", maskSecrets(text))
  item.append(el("strong", "", role === "user" ? tr("你") : tr("伙伴")), body)
  return { item, body }
}

export function companionLight(root: HTMLElement): () => void {
  const owner = root.closest("dialog")
  const page = el("section", "tool-list companion-light")
  const status = el("p", "muted companion-status", tr("正在加载…"))
  const error = el("p", "problem companion-status")
  status.setAttribute("role", "status")
  error.setAttribute("role", "alert")
  const settings = el("details", "tool-card")
  const api = el("select")
  api.setAttribute("aria-label", "API")
  api.add(new Option("Anthropic Messages", "anthropic-messages"))
  api.add(new Option("OpenAI Chat Completions", "openai-completions"))
  const url = field(tr("服务地址"), "url")
  const model = field(tr("模型名称"))
  const key = field(tr("API 密钥"), "password")
  const keyStatus = el("small", "muted")
  const save = button(tr("保存设置"), undefined, "primary")
  const forget = button(tr("忘记密钥"), undefined, "danger")
  const form = el("div", "tool-list")
  form.append(
    api,
    url,
    model,
    el("small", "muted", tr("仅支持 HTTPS 或本机回环 HTTP 地址。")),
    key,
    keyStatus,
    row(save, forget),
  )
  settings.append(el("summary", "", tr("模型设置")), form)
  const history = el("div", "agent-log")
  history.setAttribute("role", "log")
  history.setAttribute("aria-label", tr("聊天记录"))
  history.style.maxHeight = "40vh"
  const target = el("p", "muted memory-text")
  const draft = el("textarea")
  draft.rows = 3
  draft.placeholder = tr("消息")
  draft.setAttribute("aria-label", tr("草稿"))
  const send = button(tr("发送"), undefined, "primary")
  const stop = button(tr("停止生成"))
  stop.hidden = true
  const clear = button(tr("清空聊天记录"), undefined, "danger")
  const reload = button(tr("重新读取"))
  const content = el("div", "tool-list")
  content.append(target, settings, history, draft, row(send, stop, clear))
  content.hidden = true
  reload.hidden = true
  page.append(content, status, error, reload)
  root.append(page)

  let state: State | undefined
  let active = true
  let busy = false
  let timer: number | undefined
  let saving = Promise.resolve()
  let pending: ReturnType<typeof Companion> | undefined
  let off: (() => void) | undefined
  let prompt: HTMLDialogElement | undefined
  let stopped = false

  function fail(reason: unknown) {
    if (!active) return
    const text = reason instanceof Error ? reason.message : String(reason)
    const code = /companion-light\/([\w-]+)/.exec(text)?.[1]
    error.textContent = errors[code ?? ""] ?? tr("伙伴操作失败，请稍后再试。")
    reload.hidden = !!state && code !== "changed" && code !== "storage"
  }

  function sameTarget() {
    return state?.api === api.value && state.baseURL === url.value.trim()
  }
  function changed() {
    return !sameTarget() || model.value.trim() !== state?.model || !!key.value
  }
  function controls() {
    if (!state) return
    api.disabled = url.disabled = model.disabled = key.disabled = draft.disabled = busy
    save.disabled = busy || !changed()
    forget.hidden = !state.hasKey
    forget.disabled = busy || changed()
    keyStatus.textContent =
      state.hasKey && sameTarget()
        ? tr("密钥已保存。留空可继续使用，仅限当前 API 和地址。")
        : tr("自定义服务可留空。DeepSeek 需要密钥。")
    send.disabled = busy || !draft.value.trim()
    clear.disabled = busy || (!state.lines.length && !draft.value)
    reload.disabled = busy
  }
  api.onchange = url.oninput = () => {
    key.value = ""
    controls()
  }
  model.oninput = key.oninput = controls

  function historyView() {
    if (!state) return
    history.hidden = !state.lines.length
    history.replaceChildren(...state.lines.map(line => bubble(line).item))
    history.scrollTop = history.scrollHeight
  }

  function display(next: State, op: string) {
    state = next
    if (op === "lightLoad" || op === "lightConfigure") {
      api.value = next.api
      url.value = next.baseURL
      model.value = next.model
      key.value = ""
      target.textContent = maskSecrets([next.model, next.baseURL].join(" · "))
      settings.open = op === "lightLoad" && !next.hasKey
    }
    draft.value = next.draft
    content.hidden = false
    reload.hidden = true
    historyView()
  }

  // A draft write advances the same revision as a completed turn. A late
  // acknowledgement must never overwrite text typed while that write ran.
  function flush(text = draft.value) {
    clearTimeout(timer)
    const write = async () => {
      if (!state || state.draft === text) return
      state = await Companion("lightDraft", { revision: state.revision, draft: text })
    }
    saving = saving.then(write, write)
    return saving
  }
  draft.oninput = () => {
    controls()
    clearTimeout(timer)
    timer = window.setTimeout(() => void flush().catch(fail), 400)
  }

  async function perform(
    op: "lightLoad" | "lightConfigure" | "lightClear" | "lightForget" | "lightSend",
    reviewed = draft.value,
  ) {
    if (!active || busy) return
    busy = true
    stopped = false
    clearTimeout(timer)
    controls()
    reload.disabled = true
    status.textContent = op === "lightSend" ? tr("正在生成…") : tr("正在加载…")
    error.textContent = ""
    try {
      if (op === "lightClear" || op === "lightLoad") await saving.catch(() => {})
      else await flush(reviewed)
      // The outer dialog loses its open flag before the queued close event.
      if (!active || owner?.open === false) return
      const args: Record<string, unknown> = { revision: state?.revision }
      if (op === "lightConfigure") {
        Object.assign(args, {
          api: api.value,
          baseURL: url.value.trim(),
          model: model.value.trim(),
          apiKey: key.value.trim(),
        })
        key.value = ""
      }
      if (op === "lightSend") {
        const id = requestID()
        Object.assign(args, { draft: reviewed, id })
        history.hidden = false
        const reply = bubble({ role: "assistant", text: "" })
        history.append(bubble({ role: "user", text: reviewed }).item, reply.item)
        history.scrollTop = history.scrollHeight
        let partial = ""
        off = Events.On("companion:light", ({ data }) => {
          if (!active || stopped || data?.id !== id) return
          const follow = history.scrollHeight - history.scrollTop - history.clientHeight < 30
          partial += data.delta
          reply.body.textContent = maskSecrets(partial)
          if (follow) history.scrollTop = history.scrollHeight
        })
        stop.hidden = false
      }
      const next: State = await (pending = Companion(op, op === "lightLoad" ? null : args))
      if (active) display(next, op)
    } catch (reason) {
      if (!stopped) fail(reason)
      if (active && op === "lightSend") historyView()
    } finally {
      pending = undefined
      off?.()
      off = undefined
      busy = false
      if (active) {
        stop.hidden = true
        stop.disabled = false
        reload.disabled = false
        status.textContent = stopped ? tr("已停止生成") : ""
        controls()
      }
    }
  }

  function confirm(op: "lightClear" | "lightForget" | "lightLoad" | "lightSend", title: string, detail = "") {
    if (!active || busy || prompt?.open) return
    const reviewed = draft.value
    const dialog = modal(title)
    let preview: HTMLElement | undefined
    prompt = dialog
    dialog.addEventListener("close", () => {
      if (prompt === dialog) prompt = undefined
    })
    if (detail) dialog.append(el("p", "", detail))
    if (op === "lightSend" && state) {
      // Match companionlight.messages: include this draft in the 24-line
      // window, then omit a leading assistant reply with no user turn.
      const lines = state.lines.slice(-23)
      if (lines[0]?.role === "assistant") lines.shift()
      dialog.append(
        el(
          "p",
          "",
          tr(
            "将本轮消息、最近 {0} 条历史消息和通用伙伴提示发送给以下模型服务。消息按原文发送，可能产生费用。",
            lines.length,
          ),
        ),
        el("p", "memory-text", maskSecrets([api.selectedOptions[0].text, state.baseURL, state.model].join(" · "))),
      )

      preview = el("div", "agent-log")
      preview.style.maxHeight = "36vh"
      preview.append(...lines.map(line => bubble(line).item), bubble({ role: "user", text: reviewed }).item)
      dialog.append(preview)
    }
    const accept = button(
      op === "lightSend" ? tr("确认发送") : tr("确定"),
      undefined,
      op === "lightSend" ? "primary" : "danger",
    )
    const cancel = button(tr("取消"))
    cancel.onclick = () => dialog.close()
    accept.onclick = () => {
      if (!active || !dialog.open) return
      dialog.close()
      if (op === "lightSend" && (changed() || draft.value !== reviewed)) return
      void perform(op, reviewed)
    }
    dialog.append(row(cancel, accept))
    dialog.showModal()
    if (preview) preview.scrollTop = preview.scrollHeight
  }
  save.onclick = () => void perform("lightConfigure")
  forget.onclick = () =>
    confirm("lightForget", tr("忘记密钥"), tr("从本机移除已保存的密钥，保留模型设置和聊天记录。"))
  clear.onclick = () =>
    confirm("lightClear", tr("清空聊天记录"), tr("删除本机轻量对话的全部消息和草稿。角色素材和密钥会保留。"))
  reload.onclick = () => {
    if (!state) void perform("lightLoad")
    else confirm("lightLoad", tr("重新读取"), tr("重新读取会替换当前草稿和未保存的模型设置。"))
  }
  send.onclick = () => {
    if (!state || busy || !draft.value.trim()) return
    if (changed()) {
      settings.open = true
      error.textContent = tr("请先保存修改后的模型设置。")
      return
    }
    if (!state.hasKey && new URL(state.baseURL).hostname === "api.deepseek.com") {
      settings.open = true
      error.textContent = errors["no-key"]
      key.focus()
      return
    }
    confirm("lightSend", tr("确认发送"))
  }
  stop.onclick = () => {
    stopped = true
    stop.disabled = true
    void pending?.cancel()
  }

  function dispose() {
    if (!active) return
    active = false
    window.removeEventListener("pagehide", dispose)
    owner?.removeEventListener("close", dispose)
    clearTimeout(timer)
    if (!busy) void flush().catch(() => {})
    key.value = ""
    prompt?.close()
    off?.()
    off = undefined
    if (!stopped) void pending?.cancel()
    page.remove()
  }
  window.addEventListener("pagehide", dispose)
  owner?.addEventListener("close", dispose)
  void perform("lightLoad")
  return dispose
}
