import { Eye, Heart, MessageSquare, type IconNode } from "lucide"
import type { Part, Post, Topic } from "../../bindings/github.com/Swkings/dsh-Go/internal/forum/models"
import { locale, tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, icon } from "../ui"

export function message(error: unknown, write = false) {
  const text = String(error)
  if (text.includes("forum/forbidden")) return tr("没有执行此操作的权限。")
  if (text.includes("forum/not-found")) return tr("未找到该话题或帖子。")
  if (text.includes("forum/rate-limited")) return tr("请求过于频繁，请稍后重试。")
  if (text.includes("forum/browser")) return tr("无法打开系统浏览器。")
  if (text.includes("forum/storage")) return tr("无法访问系统凭据存储。")
  if (text.includes("forum/clipboard") || text.includes("forum/bad-payload"))
    return tr("请复制本次授权后显示的完整密文，再试一次。")
  if (text.includes("forum/expired") || text.includes("forum/signed-out") || text.includes("forum/no-pending"))
    return tr("论坛登录已失效，请重新登录。")
  if (text.includes("forum/account-changed") || text.includes("forum/already-signed-in"))
    return tr("论坛账号已变更，请刷新后核对。")
  if (text.includes("forum/revoke")) return tr("已在本机退出，请到论坛检查并撤销授权。")
  if (text.includes("forum/invalid") && !write) return tr("论坛拒绝了请求，请检查搜索条件。")
  if (text.includes("forum/rejected") || text.includes("forum/invalid") || text.includes("forum/confirmation"))
    return tr("论坛拒绝了请求，请检查内容和权限。")
  if (write) return tr("未能确认操作结果，请在论坛核对后再试。")
  return tr("无法读取论坛内容，请稍后重试。")
}

export function failure(error: unknown, retry: () => void) {
  const row = el("div", "tool-row")
  const b = button(tr("重试"))
  b.onclick = retry
  row.append(el("span", "problem", message(error)), b)
  return row
}

export function timestamp(text: string) {
  const date = new Date(text)
  if (Number.isNaN(date.getTime())) return ""
  return date.toLocaleString(locale(), { dateStyle: "medium", timeStyle: "short" })
}

function count(node: IconNode, n: number, label: string) {
  const value = el("span", "forum-count", n.toLocaleString(locale()))
  value.title = label
  value.setAttribute("aria-label", label)
  value.prepend(icon(node, 15))
  return value
}

export function summary(topic: Topic, category?: string) {
  const info = el("span", "forum-meta muted")
  if (category) info.append(el("span", "forum-badge", maskSecrets(category)))
  if (topic.pinned) info.append(el("span", "forum-badge", tr("已置顶")))
  if (topic.closed) info.append(el("span", "", tr("此话题已关闭")))
  if (topic.archived) info.append(el("span", "", tr("已归档")))
  for (const tag of topic.tags ?? []) info.append(el("span", "", "#" + maskSecrets(tag)))
  if (topic.author) info.append(el("b", "", maskSecrets(topic.author)))
  if (topic.matchNumber) info.append(el("span", "", "#" + topic.matchNumber))
  info.append(
    el("span", "", timestamp(topic.activityAt)),
    count(MessageSquare, topic.replies, tr("回复 {0}", topic.replies)),
    count(Eye, topic.views, tr("浏览 {0}", topic.views)),
    count(Heart, topic.likes, tr("点赞 {0}", topic.likes)),
  )
  return info
}

// A second, fixed allowlist keeps hostile tags out even if the service changes.
// Text, including image descriptions and link labels, is never parsed as markup.
const tags = new Set(
  "p pre code em strong b i s sub sup kbd h1 h2 h3 h4 h5 h6 ul ol li table thead tbody tr th td details summary blockquote br hr div".split(
    " ",
  ),
)
function content(parts: Part[]) {
  const root = el("div", "forum-content markdown")
  const stack = [root as HTMLElement]
  for (const { kind, depth, text } of parts) {
    const parent = stack[depth]
    if (!parent) continue
    stack.length = depth + 1
    if (kind === "text") parent.append(maskSecrets(text ?? ""))
    else if (kind === "image")
      parent.append(el("span", "forum-image", tr("[图片]") + (text ? " " + maskSecrets(text) : "")))
    else if (tags.has(kind)) {
      const child = document.createElement(kind)
      parent.append(child)
      stack.push(child)
    }
  }
  return root
}

export function renderPost(post: Post, matched: boolean) {
  const card = el("article", "forum-post tool-card")
  const meta = el("header", "forum-meta muted")
  meta.append(el("span", "", "#" + post.number))
  if (post.author) meta.append(el("strong", "", maskSecrets(post.author)))
  if (post.replyTo) meta.append(el("span", "", tr("回复 #{0}", post.replyTo)))
  meta.append(el("span", "", timestamp(post.createdAt)))
  if (post.likes) meta.append(count(Heart, post.likes, tr("点赞 {0}", post.likes)))
  if (matched) {
    card.classList.add("forum-match")
    meta.append(el("span", "forum-badge", tr("匹配的帖子")))
  }
  card.append(meta, post.hidden ? el("p", "muted", tr("此帖已隐藏或删除。")) : content(post.parts ?? []))
  return card
}
