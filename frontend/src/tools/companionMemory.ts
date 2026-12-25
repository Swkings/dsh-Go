import { Companion } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { requestID } from "../requestID"
import { locale, translatedLabels, tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, errorText } from "../ui"
import { action, card, field, row } from "./common"

export interface Version {
  connection: string
  storeId: string
  revision: number
}
export interface Memory {
  id: string
  kind: string
  text: string
  pinned: boolean
  keywords: string[]
  source: { kind: string; sessionId?: string; messageId?: string }
  expiresAt: number | null
  updatedAt: number
}
export interface Book {
  storeId: string
  revision: number
  memories: Memory[]
  truncated?: boolean
  nextExpiryAt?: number | null
}

const kinds = translatedLabels({ fact: "事实", preference: "偏好", episode: "经历" })

export const store = ({ connection, storeId }: Version) => ({ connection, storeId })
export const changes = (v: Version) => ({ ...store(v), expectedRevision: v.revision })

export function failure(error: unknown, writing = false) {
  const code = errorText(error)
  if (code.includes("companion/conflict")) return tr("伙伴状态或记忆已改变。请重新读取并核对后再操作。")
  if (code.includes("companion/store-changed")) return tr("主机或记忆库已更换。请刷新后重新核对。")
  if (code.includes("companion/forbidden")) return tr("主机拒绝访问伙伴数据。")
  if (code.includes("companion/invalid-request")) return tr("操作未完成，请刷新后重试。")
  if (code.includes("companion/limit-reached") || code.includes("companion/too-large"))
    return tr("记忆库已满。请先删除不需要的记忆。")
  if (code.includes("companion/corrupt-store")) return tr("主机上的记忆库需要修复，请在主机上检查。")
  if (code.includes("companion/unavailable") || code.includes("companion/not-found"))
    return tr("需要启用伙伴功能的 DSH Go Bridge。")
  if (code.includes("export/dialog-failed") || code.includes("share/dialog")) return tr("无法打开文件选择器。")
  if (code.includes("export/") || code.includes("share/write"))
    return tr("伙伴数据未能导出。请检查保存位置和写入权限。")
  if (code.includes("dsh/disconnected")) return tr("请先连接主机。")
  return writing ? tr("主机未确认操作结果。请刷新核对，不要重复提交。") : tr("无法读取伙伴数据，请检查主机连接。")
}

export function formatTime(at: number) {
  return new Date(at).toLocaleString(locale())
}

export function memoryCard(memory: Memory, now: number) {
  const item = card(
    (memory.pinned ? tr("置顶 · ") : "") + kinds[memory.kind],
    maskSecrets(memory.keywords.join(" / ")),
  )
  item.append(el("p", "memory-text", maskSecrets(memory.text)))
  if (memory.expiresAt !== null) {
    const expiry = tr("到期 {0}", formatTime(memory.expiresAt))
    item.append(el("small", "muted", memory.expiresAt <= now ? tr("已过期") + " · " + expiry : expiry))
  }
  return item
}

function localDate(value: number | null) {
  if (value === null) return ""
  const date = new Date(value)
  if (!Number.isFinite(date.valueOf())) return ""
  return new Date(value - date.getTimezoneOffset() * 60000).toISOString().slice(0, 19)
}

export function editMemory(
  dialog: HTMLDialogElement,
  initial: Version,
  reload: () => Promise<void>,
  now: () => number,
  memory?: Memory,
) {
  const form = el("fieldset", "memory-editor")
  const text = el("textarea")
  text.value = maskSecrets(memory?.text ?? "")
  const initialText = text.value
  text.placeholder = tr("记忆内容")
  text.setAttribute("aria-label", text.placeholder)
  const kind = el("select")
  kind.setAttribute("aria-label", tr("记忆"))
  for (const [key, name] of Object.entries(kinds)) kind.add(new Option(name, key))
  kind.value = memory?.kind ?? "fact"
  const keywords = field(tr("关键词，以逗号分隔"), "text", maskSecrets(memory?.keywords.join(", ") ?? ""))
  const initialKeywords = keywords.value
  const label = el("label")
  const pin = field(tr("置顶"), "checkbox")
  pin.checked = memory?.pinned ?? false
  label.append(pin, tr(" 置顶"))
  const expires = el("label", "muted", tr("过期时间（本地时间，留空则不过期）"))
  const date = el("input")
  date.type = "datetime-local"
  date.step = "1"
  const original = memory?.expiresAt ?? null
  date.value = localDate(original)
  const initialDate = date.value
  expires.append(date)
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  const review = el("div", "tool-list")
  const id = memory?.id ?? requestID()
  let revision = initial.revision
  let source = memory?.source ?? { kind: "manual" }
  const save = button(tr("保存"), undefined, "primary")

  // Preserve the draft on conflict. A readback can enable another explicit
  // save, but must never apply a change under a new revision on its own.
  const recheck = action(tr("重新读取"), async () => {
    if (!dialog.open) return
    form.disabled = true
    try {
      const request = Companion("memories", store(initial))
      const cancel = () => void request.cancel()
      dialog.addEventListener("close", cancel, { once: true })
      const latest: Book = await request.finally(() => dialog.removeEventListener("close", cancel))
      if (!dialog.open) return
      if (latest.storeId !== initial.storeId) throw new Error("companion/store-changed")
      const previous = latest.memories.find(item => item.id.toLowerCase() === id.toLowerCase())
      review.replaceChildren()
      if (memory && !previous) {
        problem.textContent = tr("主机上已没有这条记忆。请保留需要的内容，不会重新创建。")
        return
      }
      if (previous) {
        review.append(el("strong", "", tr("主机上的最新记忆")), memoryCard(previous, now()))
        source = previous.source
      }
      revision = latest.revision
      problem.textContent = tr("你的草稿已保留。请核对后再保存。")
      recheck.hidden = true
      save.textContent = tr("核对后保存")
      save.disabled = false
    } catch (e) {
      problem.textContent = failure(e)
    } finally {
      form.disabled = false
    }
  })
  recheck.hidden = true
  save.onclick = async () => {
    if (!dialog.open) return
    const body = memory && text.value === initialText ? memory.text : text.value.trim()
    const words =
      memory && keywords.value === initialKeywords
        ? memory.keywords
        : keywords.value
            .split(/[,，]/)
            .map(w => w.trim())
            .filter(Boolean)
    if (!body || [...body].length > 512 || words.length > 8 || words.some(w => [...w].length > 24)) {
      problem.textContent = tr("记忆内容需为 1 至 512 个字符，最多 8 个关键词，每个不超过 24 个字符。")
      return
    }
    // Preserve milliseconds and an ambiguous local time during daylight-saving
    // transitions if the user edited only the contents.
    const expiresAt = date.value === initialDate ? original : date.value ? new Date(date.value).valueOf() : null
    if (!date.validity.valid || (expiresAt !== null && (!Number.isFinite(expiresAt) || expiresAt < 0))) {
      problem.textContent = tr("请检查过期时间。")
      return
    }
    form.disabled = true
    try {
      await Companion("remember", {
        ...store(initial),
        expectedRevision: revision,
        memory: { id, text: body, kind: kind.value, pinned: pin.checked, keywords: words, source, expiresAt },
      })
      if (!dialog.open) return
      dialog.close()
      await reload()
    } catch (e) {
      const code = errorText(e)
      problem.textContent = failure(e, true)
      if (/companion\/(conflict|request-failed|io-error)/.test(code)) {
        save.disabled = true
        recheck.hidden = false
      } else if (code.includes("companion/store-changed")) save.disabled = true
    } finally {
      form.disabled = false
    }
  }
  form.append(
    text,
    row(kind, label),
    keywords,
    expires,
    el("small", "muted", tr("到期后不再参与检索，仍可查看、编辑和导出。")),
    review,
    problem,
    row(recheck, save),
  )
  dialog.append(form)
  dialog.showModal()
  text.focus()
}
