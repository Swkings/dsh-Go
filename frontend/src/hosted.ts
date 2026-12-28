import { Copy, LockKeyhole, Trash2 } from "lucide"
import type { Draft, HostedItem } from "../bindings/github.com/Swkings/dsh-Go/internal/share/models"
import { api } from "./api"
import { locale, tr, translatedLabels } from "./i18n"
import { maskSecrets } from "./privacy"
import { replayError } from "./replayReview"
import { button, el, errorText, modal } from "./ui"
import "./hosted.css"

const issues = translatedLabels({
  "hosted/broken": "链接无效，或内容无法解密。请复制完整的分享链接。",
  "hosted/gone": "分享链接已过期或已删除。",
  "hosted/unknown": "无法确认上传结果。服务器可能已收到密文，请勿重复上传。",
  "hosted/rate-limited": "分享请求过于频繁，请稍后再试。",
  "hosted/forbidden": "分享服务拒绝了此次操作。",
  "hosted/rejected": "分享服务拒绝了此次操作。",
  "hosted/clipboard": "无法访问剪贴板，请检查系统权限。",
  "hosted/deleted-local": "远端链接已删除，本机记录清理失败。请重新删除以清理记录。",
  "hosted/undo-local": "本次运行已撤销。退出前请重新打开分享记录以重试保存，否则重启后可能继续删除。",
  "hosted/busy": "正在处理另一项分享操作。",
  "vault/unavailable": "系统安全存储不可用，请检查是否已解锁。",
  "vault/invalid": "无法读取本机的分享记录。",
})

export function hostedError(e: unknown) {
  const code = errorText(e)
  if (code.includes("share/")) return replayError(e)
  for (const key of Object.keys(issues)) if (code.includes(key)) return issues[key]
  return tr("无法连接分享服务，请稍后再试。")
}

function lockDialog(dialog: HTMLDialogElement, busy: boolean) {
  dialog.querySelector<HTMLButtonElement>("header button")!.disabled = busy
  dialog.oncancel = busy ? e => e.preventDefault() : null
}

function confirmDelete(item: HostedItem, scheduled: (item: HostedItem) => void) {
  const dialog = modal(tr("确认删除"))
  dialog.className = "hosted-dialog"
  const cancel = button(tr("取消"))
  const remove = button(tr("删除"), Trash2, "danger")
  const actions = el("div", "actions")
  const status = el("p")
  status.setAttribute("role", "status")
  actions.append(remove, cancel)
  dialog.append(
    el("strong", "", maskSecrets(item.title)),
    el("p", "", tr("删除后链接将失效，已保存的副本仍可使用。")),
    el("p", "", tr("确认后有 4 秒可撤销。关闭窗口不会取消删除。退出后，下次读取分享记录时会继续处理。")),
    status,
    actions,
  )
  cancel.onclick = () => dialog.close()
  remove.onclick = async () => {
    remove.disabled = cancel.disabled = true
    lockDialog(dialog, true)
    try {
      const pending = await api.deleteHosted(item.id, true)
      dialog.close()
      scheduled(pending)
    } catch (e) {
      lockDialog(dialog, false)
      status.className = "problem"
      status.textContent = hostedError(e)
      cancel.textContent = tr("关闭")
      cancel.disabled = false
    }
  }
  dialog.showModal()
}

// The native owner runs the deadline even after this view closes. Timers
// here only update the displayed receipt and never dispatch a deletion.
function pendingDelete(row: HTMLElement, item: HostedItem, show: (item?: HostedItem) => void) {
  const status = el("div", "muted")
  status.setAttribute("role", "status")
  if (!item.saved) row.append(el("p", "problem", tr("删除请求未保存。请保持应用运行，直到删除完成。")))
  row.append(status)
  let timer: number
  const undo = button(tr("撤销删除"))
  const refresh = async () => {
    if (!row.isConnected) return
    undo.remove()
    status.textContent = tr("正在删除链接…")
    try {
      const next = (await api.hostedLinks())?.find(link => link.id === item.id)
      if (!row.isConnected) return
      if (next?.deleteAt === item.deleteAt) timer = window.setTimeout(refresh, 500)
      else show(next)
    } catch (e) {
      status.className = "problem"
      status.textContent = hostedError(e)
    }
  }
  const remaining = item.deleteAt - Date.now()
  if (remaining > 0) {
    status.textContent = tr("删除待处理，可在剩余时间内撤销。")
    undo.onclick = async () => {
      clearTimeout(timer)
      undo.disabled = true
      try {
        await api.undoDeleteHosted(item.id, item.deleteAt)
        show({ ...item, deleteAt: 0, deleteError: "" })
      } catch (e) {
        if (errorText(e).includes("hosted/undo-local")) {
          undo.remove()
          status.className = "problem"
          status.textContent = hostedError(e)
        } else if (Date.now() < item.deleteAt && !errorText(e).includes("hosted/gone")) {
          status.className = "problem"
          status.textContent = hostedError(e)
          undo.disabled = false
          timer = window.setTimeout(refresh, item.deleteAt - Date.now())
        } else await refresh()
      }
    }
    row.append(undo)
  }
  timer = window.setTimeout(refresh, Math.max(0, remaining))
}

function linkRow(item: HostedItem, onDeleted: (row: HTMLElement) => void, open?: (id: string) => void) {
  const row = el("article", "hosted-link")
  const show = (next?: HostedItem) => {
    if (!row.isConnected) return
    if (!next) {
      onDeleted(row)
      return
    }
    const replacement = linkRow(next, onDeleted, open)
    row.replaceWith(replacement)
    replacement.querySelector("button")?.focus()
  }
  const expired = item.expiresAt > 0 && item.expiresAt <= Date.now()
  const date = (value: number) => new Date(value).toLocaleString(locale())
  const valid = expired
    ? tr("已过期")
    : item.expiresAt
      ? tr("{0} 到期", date(item.expiresAt))
      : tr("永久有效")
  const status = el("div", "muted")
  status.setAttribute("role", "status")
  const actions = el("div", "actions")
  row.append(el("strong", "", maskSecrets(item.title)), el("small", "", date(item.createdAt) + " · " + valid))
  if (item.deleteAt) {
    pendingDelete(row, item, show)
    return row
  }
  if (item.deleteError) row.append(el("p", "problem", hostedError(new Error(item.deleteError))))
  if (!item.saved)
    row.append(
      el("p", "problem", tr("链接已生效，但未能安全保存。退出前请重新打开分享记录以重试保存，或删除链接。")),
    )
  const remove = button(tr("删除"), Trash2, "danger")
  remove.onclick = () => confirmDelete(item, show)
  actions.append(remove)
  if (!expired && item.deleteError !== "hosted/deleted-local") {
    if (open) {
      const read = button(tr("打开回放"))
      read.onclick = () => open(item.id)
      actions.append(read)
    }
    const copy = button(tr("复制链接"), Copy, open ? "" : "primary")
    copy.onclick = async () => {
      copy.disabled = true
      try {
        await api.copyHosted(item.id)
        status.className = "muted"
        status.textContent = tr("已复制")
      } catch (e) {
        status.className = "problem"
        status.textContent = hostedError(e)
      } finally {
        copy.disabled = false
      }
    }
    actions.append(copy)
  }
  row.append(actions, status)
  return row
}

export function confirmHosted(review: HTMLDialogElement, draft: Draft) {
  const dialog = modal(tr("在线加密分享"))
  dialog.className = "hosted-dialog"
  const content = el("section")
  const ttl = el("select")
  ttl.add(new Option(tr("7 天"), "7d"))
  ttl.add(new Option(tr("30 天"), "30d"))
  ttl.add(new Option(tr("永久有效"), "forever"))
  ttl.value = "30d"
  const label = el("label", "", tr("有效期"))
  label.append(ttl)
  const scope = el("ul")
  scope.append(
    el(
      "li",
      "",
      tr("标题、时间和已核对的 {0} 条记录。保留可见文件名，不含附件内容。", draft.entries?.length),
    ),
  )
  if (draft.thinking) scope.append(el("li", "", tr("包含思考过程")))
  if (draft.tools) scope.append(el("li", "", tr("包含工具调用和输出")))
  const cancel = button(tr("取消"))
  cancel.onclick = () => dialog.close()
  const share = button(tr("加密并上传"), LockKeyhole, "primary")
  const actions = el("div", "actions")
  actions.append(cancel, share)
  const status = el("p")
  status.setAttribute("role", "status")
  content.append(
    el("strong", "", maskSecrets(draft.title)),
    scope,
    el(
      "p",
      "",
      tr("在本机加密后上传到 go.chimneys.ai。完整链接含解密密钥，任何获得链接的人都能阅读并保存副本。"),
    ),
    label,
    status,
    actions,
  )
  share.onclick = async () => {
    ttl.disabled = cancel.disabled = share.disabled = true
    lockDialog(dialog, true)
    status.className = ""
    status.textContent = tr("正在加密并上传…")
    try {
      const item = await api.publishHosted(draft, ttl.value, true)
      review.close()
      content.replaceChildren(
        el("p", "", tr("分享链接已创建，可在「对话回放」中管理。")),
        linkRow(item, () => dialog.close()),
      )
      content.querySelector<HTMLButtonElement>("button.primary")?.focus()
    } catch (e) {
      status.className = "problem"
      status.textContent = hostedError(e)
      cancel.disabled = false
      if (!errorText(e).includes("hosted/unknown")) ttl.disabled = share.disabled = false
    } finally {
      lockDialog(dialog, false)
    }
  }
  dialog.append(content)
  dialog.showModal()
}

export async function hostedHistory(open: (id: string) => void) {
  const dialog = modal(tr("我的分享链接"))
  dialog.className = "hosted-dialog"
  const list = el("div")
  const status = el("p")
  status.setAttribute("role", "status")
  status.textContent = tr("正在读取分享记录…")
  dialog.append(el("p", "", tr("仅显示本机创建的链接。请只向可信的人发送完整链接。")), list, status)
  dialog.showModal()
  try {
    const items = await api.hostedLinks()
    if (!dialog.open) return
    const empty = () => (status.textContent = list.childElementCount ? "" : tr("本机暂无分享记录。"))
    for (const item of items ?? []) {
      const row = linkRow(
        item,
        row => {
          row.remove()
          empty()
        },
        id => {
          dialog.close()
          open(id)
        },
      )
      list.append(row)
    }
    empty()
  } catch (e) {
    status.className = "problem"
    status.textContent = hostedError(e)
  }
}
