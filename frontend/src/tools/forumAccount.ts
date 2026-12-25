import { Bell, LogIn, PenLine } from "lucide"
import { ForumAccount } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Status, User } from "../../bindings/github.com/Swkings/dsh-Go/internal/forum/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, modal } from "../ui"
import { message } from "./forumRender"

export function forumAccount(
  changed: () => void,
  create: (user: User) => void,
  notifications: (user: User) => void,
) {
  const panel = el("div", "forum-account")
  const actions = el("div", "tool-row")
  const searchNotice = tr("搜索词将发送至 {0}。", "forum.chimneys.ai")
  const help = el("p", "muted", searchNotice)
  const error = el("div", "problem")
  error.setAttribute("role", "status")
  panel.append(actions, help, error)
  let state: Status | undefined
  let request: ReturnType<typeof ForumAccount> | undefined
  let confirmation: HTMLDialogElement | undefined
  let active = true
  let canCreate = false

  function confirmExit(owner: number) {
    const dialog = (confirmation = modal(tr("退出登录")))
    const leave = button(tr("退出登录"), undefined, "danger")
    leave.onclick = () => {
      dialog.close()
      void run("signOut", owner)
    }
    const cancel = button(tr("取消"))
    cancel.onclick = () => dialog.close()
    const controls = el("div", "actions")
    controls.append(cancel, leave)
    dialog.append(el("p", "", tr("将退出本机论坛账号并请求撤销授权。")), controls)
    dialog.showModal()
  }

  function draw() {
    actions.replaceChildren()
    const user = state?.user
    help.textContent = searchNotice
    if (user || state?.problem) {
      if (user) {
        actions.append(el("strong", "forum-user", maskSecrets("@" + user.username)))
        const bell = button(user.unread ? tr("通知，{0} 条未读", user.unread) : tr("通知"), Bell)
        bell.onclick = () => notifications(user)
        actions.append(bell)
        if (user.canCreateTopic) {
          const post = button(tr("发帖"), PenLine, "primary")
          post.disabled = !canCreate
          post.onclick = () => create(user)
          actions.append(post)
        }
      } else actions.append(el("strong", "", tr("无法确认当前用户，请刷新。")))
      const owner = user?.id ?? state!.owner
      const signOut = button(tr("退出登录"))
      signOut.onclick = () => confirmExit(owner)
      actions.append(signOut)
    } else if (state?.waiting) {
      help.textContent = tr("在浏览器中授权后，复制完整密文。点击完成登录时应用将读取系统剪贴板。")
      const finish = button(tr("完成登录"), LogIn, "primary")
      const cancel = button(tr("取消登录"))
      finish.onclick = () => void run("complete")
      cancel.onclick = () => void run("cancel")
      actions.append(finish, cancel)
    } else {
      const start = button(tr("登录论坛"), LogIn)
      start.onclick = () => void run("begin")
      actions.append(start, el("span", "muted", tr("发帖、回复、点赞")))
    }
  }

  async function run(action: string, owner = 0) {
    if (!active || request) return
    const previous = state
    error.textContent = ""
    actions.replaceChildren(el("span", "muted", tr("正在检查账号状态…")))
    const req = (request = ForumAccount(action, owner))
    try {
      const next = await req
      if (!active) return
      state = next
    } catch (e) {
      if (!active) return
      error.textContent = message(e)
      // Keep the browser challenge on a paste failure. Sign-out may already
      // have removed the local key even when the server did not confirm it.
      if (action !== "complete" || !/forum\/(clipboard|bad-payload)/.test(String(e))) state = undefined
    } finally {
      request = undefined
    }
    draw()
    if (previous?.user?.id !== state?.user?.id || (!previous && (!state || state.problem))) changed()
  }

  void run("status")
  return {
    panel,
    user: () => (request ? undefined : (state?.user ?? undefined)),
    refresh: () => run("status"),
    available(value: boolean) {
      canCreate = value
      if (state?.user && !request) draw()
    },
    updateUnread(user: User, count: number) {
      if (state?.user !== user || !active || request) return
      user.unread = count
      draw()
    },
    dispose() {
      active = false
      confirmation?.close()
      void request?.cancel()
    },
  }
}
