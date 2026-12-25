import { ArrowLeft, Heart, Reply } from "lucide"
import {
  ForumLike,
  ForumPosts,
  ForumTopic,
  ForumTopicAt,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Detail, Post, Topic, User } from "../../bindings/github.com/Swkings/dsh-Go/internal/forum/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { compose } from "./forumCompose"
import { failure, message, renderPost, summary } from "./forumRender"

export type Destination = Pick<Topic, "id" | "title"> &
  Partial<Pick<Topic, "matchNumber" | "matchId" | "categoryId">>

export function openTopic(
  root: HTMLElement,
  topic: Destination,
  category: string | undefined,
  back: () => void,
  user?: User,
) {
  const close = button(tr("返回列表"), ArrowLeft, "forum-back")
  close.onclick = back
  const title = el("h2", "", maskSecrets(topic.title))
  const meta = el("div")
  const actions = el("div", "tool-row")
  const result = el("div", "muted")
  result.setAttribute("role", "status")
  const earlier = button(tr("加载更早回复"))
  const list = el("div", "tool-list")
  const more = button(tr("加载更多回复"))
  const status = el("div", "muted")
  status.setAttribute("role", "status")
  root.replaceChildren(close, title, meta, actions, result, earlier, list, status, more)
  root.scrollTop = 0
  close.focus({ preventScroll: true })
  earlier.hidden = more.hidden = true

  let alive = true
  let dialog: HTMLDialogElement | undefined
  let number = topic.matchNumber
  let match = topic.matchId
  let request: ReturnType<typeof ForumTopic> | ReturnType<typeof ForumPosts> | undefined
  async function load() {
    void request?.cancel()
    earlier.hidden = more.hidden = true
    actions.replaceChildren()
    list.replaceChildren()
    status.replaceChildren(tr("正在加载…"))
    const req = (request = number && !match ? ForumTopicAt(topic.id, number) : ForumTopic(topic.id))
    try {
      const detail = await req
      if (!alive || request !== req) return
      title.textContent = maskSecrets(detail.topic.title)
      meta.replaceChildren(summary(detail.topic, category))
      browse(detail)
    } catch (error) {
      if (alive && request === req) status.replaceChildren(failure(error, load))
    }
  }

  function browse(detail: Detail) {
    const cached = new Map((detail.posts ?? []).map(p => [p.id, p]))
    const ids = [...new Set(detail.stream?.length ? detail.stream : cached.keys())]
    const size = detail.chunkSize
    const target = match || detail.posts?.find(p => p.number === number)?.id
    const index = target ? ids.indexOf(target) : -1
    let start = 0,
      end = 0

    function reply(replyTo: number) {
      const b = button(replyTo ? tr("回复 #{0}", replyTo) : tr("回复话题"), Reply)
      b.onclick = () => {
        if (!user || !alive) return
        dialog = compose(user, { topicId: topic.id, title: detail.topic.title, replyTo }, sent => {
          if (!alive) return
          if (sent.queued) {
            result.textContent = tr("已提交，审核后可见")
            return
          }
          number = sent.post?.number
          match = number ? undefined : sent.post?.id
          result.textContent = tr("已发布")
          void load()
        })
      }
      return b
    }

    if (user && detail.canReply) actions.append(reply(0))
    function card(post: Post) {
      const article = renderPost(post, post.id === target)
      if (!user || post.hidden) return article
      const row = el("div", "tool-row")
      if (detail.canReply) row.append(reply(post.number))
      if (post.liked || post.canLike) {
        const owner = user.id
        const like = button(post.liked ? tr("取消点赞") : tr("点赞"), Heart)
        like.setAttribute("aria-pressed", String(post.liked))
        like.disabled = post.liked && !post.canUnlike
        const error = el("div", "tool-row")
        const refresh = button(tr("刷新"))
        async function react(change: boolean) {
          if (!alive || !article.isConnected) return
          like.disabled = refresh.disabled = true
          try {
            if (change) await ForumLike(owner, post.id, !post.liked)
            if (!alive || !article.isConnected) return
            const refreshed = await ForumPosts(topic.id, [post.id])
            if (!alive || !article.isConnected) return
            const current = refreshed?.find(p => p.id === post.id)
            if (!current) {
              error.textContent = tr("未找到该话题或帖子。")
              return
            }
            cached.set(post.id, current)
            article.replaceWith(card(current))
          } catch (e) {
            refresh.disabled = false
            error.replaceChildren(el("span", "problem", message(e, change)), refresh)
          }
        }
        like.onclick = () => void react(true)
        refresh.onclick = () => void react(false)
        row.append(like, error)
      }
      if (row.childElementCount) article.append(row)
      return article
    }

    // Match the server's explicit ID order, not post numbers (deleted replies leave gaps).
    async function page(offset: number, limit: number, prepend = false) {
      let req: ReturnType<typeof ForumPosts> | undefined
      earlier.disabled = more.disabled = true
      status.replaceChildren(tr("正在加载…"))
      if (prepend) earlier.after(status)
      else more.before(status)
      try {
        const chunk = ids.slice(offset, limit)
        const missing = chunk.filter(id => !cached.has(id))
        if (missing.length) {
          req = request = ForumPosts(topic.id, missing)
          const posts = await req
          if (!alive || request !== req) return
          for (const p of posts ?? []) cached.set(p.id, p)
        }
        const fragment = document.createDocumentFragment()
        for (const id of chunk) {
          const post = cached.get(id)
          if (post) fragment.append(card(post))
        }
        const height = root.scrollHeight
        if (prepend) {
          start = offset
          list.prepend(fragment)
        } else {
          if (!end) start = offset
          end = limit
          list.append(fragment)
        }
        status.replaceChildren()
        if (
          !list.childElementCount ||
          (number && !target) ||
          (target && (index < 0 || (offset <= index && index < limit && !cached.has(target))))
        )
          status.textContent = tr("未找到该话题或帖子。")
        earlier.hidden = start === 0
        more.hidden = end >= ids.length
        if (prepend) root.scrollTop += root.scrollHeight - height
        else if (index >= offset && index < limit)
          list.querySelector(".forum-match")?.scrollIntoView?.({ block: "center" })
        earlier.disabled = more.disabled = false
      } catch (error) {
        if (alive && request === req) status.replaceChildren(failure(error, () => page(offset, limit, prepend)))
      }
    }
    earlier.onclick = () => void page(Math.max(0, start - size), start, true)
    more.onclick = () => void page(end, Math.min(ids.length, end + size))
    let offset = index < 0 ? 0 : Math.floor(index / size) * size
    if (number && !match && index >= 0) {
      // An anchored response can also carry a distant first post. Walk
      // only the contiguous slice so the gap stays paged, even on a long thread.
      offset = index
      while (offset > 0 && index - offset + 1 < size && cached.has(ids[offset - 1])) offset--
    }
    void page(offset, Math.min(offset + size, ids.length))
  }
  void load()
  return () => {
    alive = false
    dialog?.close()
    void request?.cancel()
  }
}
