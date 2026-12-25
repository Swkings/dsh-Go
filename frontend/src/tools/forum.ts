import { MessagesSquare, RefreshCw, Search } from "lucide"
import { ForumCategories, ForumTopics } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Category, Query, Topic } from "../../bindings/github.com/Swkings/dsh-Go/internal/forum/models"
import type { Tool } from "../shell"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el, iconButton } from "../ui"
import { forumAccount } from "./forumAccount"
import { compose } from "./forumCompose"
import { notices } from "./forumNotifications"
import { failure, summary } from "./forumRender"
import { openTopic, type Destination } from "./forumTopic"
import "./forum.css"

export const forum: Tool = {
  id: "forum",
  get label() {
    return tr("社区论坛")
  },
  icon: MessagesSquare,
  get group() {
    return tr("个性化")
  },
  requiresConnection: false,
  mount(root) {
    root.classList.add("forum")
    const view = el("div", "forum-browser")
    const header = el("div", "tool-row")
    const refresh = iconButton(tr("刷新"), RefreshCw)
    header.append(el("h2", "", tr("社区论坛")), refresh)
    const form = el("form", "tool-row")
    const input = el("input")
    input.type = "search"
    input.autocomplete = "off"
    input.placeholder = tr("搜索论坛")
    input.setAttribute("aria-label", input.placeholder)
    const search = button(tr("搜索"), Search, "primary")
    search.type = "submit"
    form.append(input, search)
    const latest = button(tr("最新话题"))
    const top = button(tr("本月热门"))
    const select = el("select")
    select.setAttribute("aria-label", tr("分类"))
    select.append(new Option(tr("全部分类"), ""))
    const filters = el("div", "tool-row forum-filters")
    filters.append(latest, top, select)
    const categoryError = el("div")
    const list = el("div", "forum-list")
    const status = el("div", "muted")
    status.setAttribute("role", "status")
    const more = button(tr("加载更多"))
    const categories = new Map<number, Category>()
    let categoryTask: ReturnType<typeof ForumCategories> | undefined
    let task: ReturnType<typeof ForumTopics> | undefined
    let disposeTopic: (() => void) | undefined
    let dialog: HTMLDialogElement | undefined
    let query: Query = { feed: "latest", page: 0 }
    let items: Topic[] = []
    const account = forumAccount(
      () => {
        // Drop results and categories fetched with the previous credentials.
        dialog?.close()
        disposeTopic?.()
        disposeTopic = undefined
        root.replaceChildren(view)
        items = []
        draw()
        categories.clear()
        select.options.length = 1
        void getCategories()
        choose("latest")
      },
      user => {
        dialog = compose(
          user,
          { categories: [...categories.values()], selected: query.category?.id },
          (result, title) => {
            if (result.queued) {
              status.textContent = tr("已提交，审核后可见")
              return
            }
            show({ id: result.topicId, title })
            void load({ ...query, page: 0 })
          },
        )
      },
      user => {
        dialog = notices(user, account.updateUnread, n => {
          show({ id: n.topicId, title: n.title, matchNumber: n.postNumber })
        })
      },
    )
    view.append(header, account.panel, form, filters, categoryError, list, status, more)
    root.append(view)

    function show(topic: Destination, b?: HTMLButtonElement) {
      const scroll = root.scrollTop
      disposeTopic = openTopic(
        root,
        topic,
        categories.get(topic.categoryId ?? 0)?.name,
        () => {
          disposeTopic?.()
          disposeTopic = undefined
          root.replaceChildren(view)
          root.scrollTop = scroll
          if (b?.isConnected) b.focus({ preventScroll: true })
        },
        account.user(),
      )
    }

    function draw() {
      list.replaceChildren()
      for (const t of items) {
        const b = button("", undefined, "forum-topic")
        b.append(el("strong", "", maskSecrets(t.title)))
        if (t.excerpt) b.append(el("span", "forum-excerpt muted", maskSecrets(t.excerpt)))
        b.append(summary(t, categories.get(t.categoryId)?.name))
        b.onclick = () => show(t, b)
        list.append(b)
      }
    }

    async function getCategories() {
      void categoryTask?.cancel()
      categoryError.replaceChildren()
      select.disabled = true
      account.available(false)
      const req = (categoryTask = ForumCategories())
      try {
        const data = await req
        if (req !== categoryTask) return
        for (const c of data ?? []) {
          categories.set(c.id, c)
          select.append(new Option(maskSecrets(c.name), String(c.id)))
        }
        select.disabled = !categories.size
        account.available([...categories.values()].some(c => c.canCreate))
        draw()
      } catch (error) {
        if (req === categoryTask) categoryError.replaceChildren(failure(error, getCategories))
      }
    }

    async function load(next: Query) {
      void task?.cancel()
      const req = (task = ForumTopics(next))
      const changed =
        query.feed !== next.feed || query.category?.id !== next.category?.id || query.search !== next.search
      if (changed) {
        query = next
        items = []
        draw()
      }
      latest.setAttribute("aria-pressed", String(next.feed === "latest"))
      top.setAttribute("aria-pressed", String(next.feed === "top"))
      select.value = next.category ? String(next.category.id) : ""
      status.replaceChildren(tr("正在加载…"))
      more.hidden = true
      try {
        const page = await req
        if (req !== task) return
        query = next
        if (!next.page) items = []
        const seen = new Set(items.map(key))
        for (const t of page.topics ?? []) {
          if (seen.has(key(t))) continue
          seen.add(key(t))
          items.push(t)
        }
        draw()
        more.hidden = !page.hasMore
        status.replaceChildren()
        if (!items.length)
          status.textContent = next.feed === "search" ? tr("没有找到匹配的帖子。") : tr("暂无话题")
      } catch (error) {
        if (req === task) status.replaceChildren(failure(error, () => load(next)))
      }
    }

    function choose(feed: string, category?: Category) {
      input.value = ""
      void load({ feed, category, page: 0 })
    }
    latest.onclick = () => choose("latest")
    top.onclick = () => choose("top")
    select.onchange = () =>
      select.value ? choose("category", categories.get(Number(select.value))) : choose("latest")
    form.onsubmit = e => {
      e.preventDefault()
      const search = input.value.trim()
      if (search) void load({ feed: "search", search, page: 0 })
      else choose("latest")
    }
    more.onclick = () => void load({ ...query, page: query.page + 1 })
    refresh.onclick = async () => {
      const previous = task
      await account.refresh()
      if (previous === task) void load({ ...query, page: 0 })
    }
    void getCategories()
    void load(query)
    return () => {
      disposeTopic?.()
      account.dispose()
      dialog?.close()
      void categoryTask?.cancel()
      void task?.cancel()
      categoryTask = undefined
      task = undefined
    }
  },
}

function key(topic: Topic) {
  return topic.id + "/" + topic.matchNumber
}
