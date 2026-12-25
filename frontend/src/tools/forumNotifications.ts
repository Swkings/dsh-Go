import { RefreshCw } from "lucide"
import {
  ForumMarkRead,
  ForumNotifications,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Notification, User } from "../../bindings/github.com/Swkings/dsh-Go/internal/forum/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, iconButton, modal } from "../ui"
import { failure, message, timestamp } from "./forumRender"

function describe(n: Notification) {
  const actor = maskSecrets(n.actor) || tr("有人")
  switch (n.type) {
    case 1:
      return tr("{0} 提到了你", actor)
    case 2:
      return tr("{0} 回复了你", actor)
    case 3:
      return tr("{0} 引用了你", actor)
    case 4:
      return tr("{0} 编辑了你的帖子", actor)
    case 5:
      return n.count > 1 ? tr("{0} 等 {1} 人赞了你", actor, n.count) : tr("{0} 赞了你", actor)
    case 6:
      return tr("{0} 发来私信", actor)
    case 7:
      return tr("{0} 邀请你加入私信", actor)
    case 9:
      return tr("{0} 发了新回复", actor)
    case 10:
      return tr("{0} 移动了你的帖子", actor)
    case 11:
      return tr("{0} 链接了你的帖子", actor)
    case 12:
      return tr("获得徽章「{0}」", maskSecrets(n.badgeName))
    case 13:
      return tr("{0} 邀请你参与话题", actor)
    case 15:
      return tr("{0} 提到了你所在的群组", actor)
    case 17:
      return tr("{0} 发了新话题", actor)
    case 18:
      return tr("话题提醒")
    case 19:
      return tr("{0} 赞了你的 {1} 个帖子", actor, n.count)
    case 20:
      return tr("你的帖子已通过审核")
    case 24:
      return tr("书签提醒")
    case 25:
      return tr("{0} 回应了你", actor)
    default:
      return tr("新通知")
  }
}

export function notices(user: User, update: (user: User, count: number) => void, open: (n: Notification) => void) {
  const dialog = modal(tr("通知"))
  dialog.classList.add("forum-dialog")
  const actions = el("div", "tool-row")
  const refresh = iconButton(tr("刷新"), RefreshCw)
  const all = button(tr("全部已读"))
  actions.append(el("strong", "", maskSecrets("@" + user.username)), all, refresh)
  const list = el("div", "forum-list")
  const status = el("div", "muted")
  status.setAttribute("role", "status")
  const more = button(tr("加载更多"))
  more.hidden = true
  dialog.append(actions, list, status, more)
  const rows = new Map<number, Notification>()
  let request: ReturnType<typeof ForumNotifications> | undefined
  let offset = 0
  function busy(value: boolean) {
    refresh.disabled = more.disabled = value
    all.disabled = value || (![...rows.values()].some(n => !n.read) && !user.unread)
    list.inert = value
  }

  async function mark(n?: Notification) {
    if (!dialog.open || refresh.disabled) return
    if (!n?.read) {
      busy(true)
      try {
        await ForumMarkRead(user.id, n?.id ?? 0)
        if (n) n.read = true
        else for (const item of rows.values()) item.read = true
        update(user, n ? Math.max(0, user.unread - 1) : 0)
        draw()
      } catch (e) {
        status.textContent = message(e, true)
        return
      } finally {
        busy(false)
      }
    }
    if (n?.topicId && dialog.open) {
      dialog.close()
      open(n)
    }
  }

  function draw() {
    list.replaceChildren()
    for (const n of rows.values()) {
      const item = button("", undefined, "forum-topic")
      const heading = el("span", "forum-meta")
      if (!n.read) heading.append(el("span", "forum-badge", tr("未读")))
      heading.append(el("strong", "", describe(n)), el("small", "", timestamp(n.createdAt)))
      item.append(heading)
      if (n.title) item.append(el("span", "forum-excerpt", maskSecrets(n.title)))
      item.disabled = !n.topicId && n.read
      item.onclick = () => void mark(n)
      list.append(item)
    }
    status.textContent = rows.size ? "" : tr("还没有通知")
  }

  async function load(start: number) {
    if (!dialog.open || refresh.disabled) return
    busy(true)
    status.textContent = tr("正在加载…")
    more.hidden = true
    try {
      const page = await (request = ForumNotifications(start))
      if (!dialog.open) return
      if (start === 0) rows.clear()
      for (const item of page.items ?? []) rows.set(item.id, item)
      offset = start + (page.items?.length ?? 0)
      more.hidden = !page.hasMore
      draw()
    } catch (e) {
      if (dialog.open) status.replaceChildren(failure(e, () => load(start)))
    } finally {
      busy(false)
    }
  }

  dialog.addEventListener("close", () => void request?.cancel())
  refresh.onclick = () => void load(0)
  all.onclick = () => void mark()
  more.onclick = () => void load(offset)
  dialog.showModal()
  void load(0)
  return dialog
}
