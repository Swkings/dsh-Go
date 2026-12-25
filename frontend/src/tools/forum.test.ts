// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { forum } from "./forum"
import type { ToolContext } from "../shell"
import { renderPost } from "./forumRender"

const api = vi.hoisted(() => ({
  ForumAccount: vi.fn(),
  ForumCategories: vi.fn(),
  ForumTopics: vi.fn(),
  ForumTopic: vi.fn(),
  ForumTopicAt: vi.fn(),
  ForumPosts: vi.fn(),
  ForumLike: vi.fn(),
  ForumPublish: vi.fn(),
  ForumNotifications: vi.fn(),
  ForumMarkRead: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => api)

function ready(value: unknown) {
  return Object.assign(Promise.resolve(value), { cancel: vi.fn() })
}
function failed(reason: string) {
  return Object.assign(Promise.reject(new Error(reason)), { cancel: vi.fn() })
}
function pending() {
  let resolve!: (value: unknown) => void
  const promise = new Promise<unknown>(done => {
    resolve = done
  })
  return { request: Object.assign(promise, { cancel: vi.fn() }), resolve }
}

const topic = (id: number) => ({
  id,
  title: "Topic " + id,
  author: "author",
  categoryId: 7,
  views: 5,
  replies: 3,
  likes: 1,
  matchNumber: 0,
  matchId: 0,
  tags: ["news"],
})
const post = (id: number) => ({
  id,
  number: id * 2 - 1,
  author: "speaker",
  parts: [{ kind: "text", depth: 0, text: "Post-" + id }],
  createdAt: "",
  hidden: false,
  liked: false,
  canLike: false,
  canUnlike: false,
  likes: 0,
  replyTo: 0,
})
const category = { id: 7, slug: "tips", name: "Tips", canCreate: true }
const root = document.createElement("section")
let dispose: void | (() => void)
function mount() {
  document.body.append(root)
  dispose = forum.mount(root, {} as ToolContext)
}
function click(label: string, area: ParentNode = root) {
  const b = [...area.querySelectorAll("button")].find(b => b.textContent === label)
  if (!b || b.disabled || b.hidden) throw new Error("missing action: " + label)
  b.click()
}
async function flush() {
  await new Promise(resolve => setTimeout(resolve, 0))
}
function list() {
  return [...root.querySelectorAll(".forum-topic strong")].map(n => n.textContent)
}
function posts() {
  return [...root.querySelectorAll(".forum-content")].map(n => n.textContent)
}

beforeEach(() => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    if (!this.open) return
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  api.ForumAccount.mockImplementation(() => ready({ signedIn: false }))
  api.ForumCategories.mockImplementation(() => ready([category]))
  api.ForumTopics.mockImplementation(() => ready({ topics: [topic(1), topic(2)], hasMore: true }))
  api.ForumTopic.mockImplementation(() =>
    ready({ topic: topic(1), stream: [1, 2, 3, 4, 5], posts: [post(1), post(2)], chunkSize: 2 }),
  )
})
afterEach(() => {
  dispose?.()
  root.replaceChildren()
  document.body.replaceChildren()
  vi.resetAllMocks()
})

describe("anonymous forum", () => {
  it("mounts offline from the host, appends without duplicates, retries the failed page and changes feeds", async () => {
    expect(forum.requiresConnection).toBe(false)
    mount()
    await flush()
    expect(list()).toEqual(["Topic 1", "Topic 2"])
    expect(root.textContent).toContain("Tips")
    expect(api.ForumTopics).toHaveBeenCalledWith({ feed: "latest", page: 0 })
    api.ForumTopics.mockImplementationOnce(() => failed("forum/rate-limited"))
    click("加载更多")
    await flush()
    expect(list()).toEqual(["Topic 1", "Topic 2"])
    expect(root.textContent).toContain("请求过于频繁")
    api.ForumTopics.mockImplementationOnce(() => ready({ topics: [topic(2), topic(3)], hasMore: false }))
    click("重试")
    await flush()
    expect(api.ForumTopics).toHaveBeenLastCalledWith({ feed: "latest", page: 1 })
    expect(list()).toEqual(["Topic 1", "Topic 2", "Topic 3"])
    const select = root.querySelector("select")!
    select.value = "7"
    select.dispatchEvent(new Event("change"))
    expect(api.ForumTopics).toHaveBeenLastCalledWith({ feed: "category", page: 0, category })
    click("本月热门")
    expect(api.ForumTopics).toHaveBeenLastCalledWith({ feed: "top", page: 0 })
    expect(select.value).toBe("")
  })

  it("submits only a deliberate search and reads the matching reply with previous and next pages", async () => {
    mount()
    await flush()
    const input = root.querySelector("input")!
    input.value = "  文档  "
    input.dispatchEvent(new Event("input"))
    expect(api.ForumTopics).toHaveBeenCalledTimes(1)
    api.ForumTopics.mockImplementationOnce(() =>
      ready({
        topics: [
          { ...topic(1), matchId: 4, matchNumber: 7 },
          { ...topic(1), matchId: 2, matchNumber: 3 },
        ],
        hasMore: false,
      }),
    )
    click("搜索")
    await flush()
    expect(api.ForumTopics).toHaveBeenLastCalledWith({ feed: "search", page: 0, search: "文档" })
    expect(list()).toEqual(["Topic 1", "Topic 1"])
    api.ForumPosts.mockImplementationOnce(() => ready([post(4), post(3)]))
    root.scrollTop = 47
    root.querySelector<HTMLButtonElement>(".forum-topic")!.click()
    await flush()
    expect(api.ForumTopic).toHaveBeenCalledWith(1)
    expect(api.ForumPosts).toHaveBeenCalledWith(1, [3, 4])
    expect(posts()).toEqual(["Post-3", "Post-4"])
    expect(root.querySelector(".forum-match")?.textContent).toContain("Post-4")
    click("加载更早回复")
    expect(api.ForumPosts).toHaveBeenCalledTimes(1)
    expect(posts()).toEqual(["Post-1", "Post-2", "Post-3", "Post-4"])
    api.ForumPosts.mockImplementationOnce(() => failed("private diagnostics"))
    click("加载更多回复")
    await flush()
    expect(root.textContent).not.toContain("private diagnostics")
    api.ForumPosts.mockImplementationOnce(() => ready([post(5)]))
    click("重试")
    await flush()
    expect(api.ForumPosts).toHaveBeenLastCalledWith(1, [5])
    expect(posts()).toEqual(["Post-1", "Post-2", "Post-3", "Post-4", "Post-5"])
    click("返回列表")
    expect(root.scrollTop).toBe(47)
    expect(root.querySelector("input")?.value).toBe("  文档  ")
    expect(api.ForumTopics).toHaveBeenCalledTimes(2)
  })

  it("cancels and ignores stale responses after changing feed, returning to results or leaving", async () => {
    const initial = pending(),
      detail = pending(),
      late = pending()
    api.ForumTopics.mockReturnValueOnce(initial.request)
    mount()
    click("本月热门")
    expect(initial.request.cancel).toHaveBeenCalledOnce()
    await flush()
    initial.resolve({ topics: [topic(7)] })
    await flush()
    expect(list()).toEqual(["Topic 1", "Topic 2"])
    api.ForumTopic.mockReturnValueOnce(detail.request)
    root.querySelector<HTMLButtonElement>(".forum-topic")!.click()
    click("返回列表")
    expect(detail.request.cancel).toHaveBeenCalledOnce()
    detail.resolve({ topic: topic(7), stream: [9], posts: [], chunkSize: 1 })
    await flush()
    expect(api.ForumPosts).not.toHaveBeenCalled()
    api.ForumTopics.mockReturnValueOnce(late.request)
    click("最新话题")
    dispose?.()
    dispose = undefined
    expect(late.request.cancel).toHaveBeenCalledOnce()
    late.resolve({ topics: [topic(8)] })
    await flush()
    expect(list()).toEqual([])
  })

  it("treats hostile markup as text and never creates external resources", async () => {
    const hostile = '<img src="https://bad.invalid/" onerror="unsafe()">'
    const card = renderPost(
      {
        ...post(1),
        parts: [
          { kind: "blockquote", depth: 0 },
          { kind: "text", depth: 1, text: hostile },
          { kind: "pre", depth: 0 },
          { kind: "code", depth: 1 },
          { kind: "text", depth: 2, text: "if 2 < 3" },
          { kind: "script", depth: 0 },
          { kind: "text", depth: 1, text: "unsafe" },
          { kind: "img", depth: 0, text: hostile },
          { kind: "image", depth: 0, text: "sample" },
          { kind: "text", depth: 0, text: "token=not-a-real-secret" },
        ],
      },
      false,
    )
    expect(card.querySelector("img,script,a,iframe,object,style,[src],[href]")).toBeNull()
    expect(card.querySelector("blockquote")?.textContent).toBe(hostile)
    expect(card.querySelector("pre code")?.textContent).toBe("if 2 < 3")
    expect(card.textContent).toContain("[图片] sample")
    expect(card.textContent).not.toContain("not-a-real-secret")
    expect(renderPost({ ...post(2), hidden: true }, false).textContent).not.toContain("Post-2")
    api.ForumTopics.mockImplementationOnce(() =>
      ready({ topics: [{ ...topic(1), title: hostile, excerpt: hostile }] }),
    )
    mount()
    await flush()
    expect(root.querySelector("img,script,a,[src],[href]")).toBeNull()
    expect(list()).toEqual([hostile])
  })
})

function account(id: number) {
  return { signedIn: true, user: { id, username: "test_" + id, unread: 2, canCreateTopic: true } }
}

function dialog() {
  const d = document.querySelector<HTMLDialogElement>("dialog[open]")
  if (!d) throw new Error("Missing forum dialog")
  return d
}
function enter(selector: string, value: string) {
  const field = dialog().querySelector<HTMLInputElement>(selector)!
  field.value = value
  field.dispatchEvent(new Event("input"))
}

describe("forum account", () => {
  it("starts system authorization explicitly, never asks the WebView for a payload and clears the previous feed", async () => {
    const first = pending()
    api.ForumTopics.mockReturnValueOnce(first.request)
    api.ForumAccount.mockImplementationOnce(() => ready({}))
      .mockImplementationOnce(() => ready({ waiting: true }))
      .mockImplementationOnce(() => failed("forum/bad-payload private diagnostics"))
      .mockImplementationOnce(() => ready(account(91)))
      .mockImplementationOnce(() => failed("forum/revoke"))
    mount()
    await flush()
    click("登录论坛")
    await flush()
    expect(root.querySelectorAll("input,textarea")).toHaveLength(1)
    expect(root.querySelector("input")!.type).toBe("search")
    click("完成登录")
    await flush()
    expect(root.textContent).toContain("完整密文")
    expect(root.textContent).not.toContain("private diagnostics")
    click("完成登录")
    await flush()
    expect(api.ForumAccount.mock.calls).toEqual([
      ["status", 0],
      ["begin", 0],
      ["complete", 0],
      ["complete", 0],
    ])
    expect(root.textContent).toContain("@test_91")
    expect(first.request.cancel).toHaveBeenCalledOnce()
    first.resolve({ topics: [topic(99)] })
    await flush()
    expect(list()).toEqual(["Topic 1", "Topic 2"])
    click("退出登录")
    expect(api.ForumAccount).toHaveBeenCalledTimes(4)
    click("退出登录", dialog())
    await flush()
    expect(api.ForumAccount).toHaveBeenLastCalledWith("signOut", 91)
    expect(root.textContent).toContain("已在本机退出")
    expect(root.textContent).not.toContain("@test_91")
  })

  it("keeps offline sign-out available without granting write access", async () => {
    api.ForumAccount.mockReturnValueOnce(ready({ problem: "forum/unavailable", owner: 73 }))
    mount()
    await flush()
    expect(root.textContent).toContain("无法确认当前用户")
    expect(root.textContent).not.toContain("发帖")
    click("退出登录")
    click("退出登录", dialog())
    await flush()
    expect(api.ForumAccount).toHaveBeenLastCalledWith("signOut", 73)
  })

  it("can abandon a pending browser authorization without reading the clipboard", async () => {
    api.ForumAccount.mockReturnValueOnce(ready({ waiting: true }))
    mount()
    await flush()
    click("取消登录")
    await flush()
    expect(api.ForumAccount.mock.calls).toEqual([
      ["status", 0],
      ["cancel", 0],
    ])
  })
})

describe("forum publishing", () => {
  it("does not offer a writable category until the signed-in response grants it", async () => {
    const categories = pending()
    api.ForumAccount.mockReturnValueOnce(ready(account(22)))
    api.ForumCategories.mockReturnValueOnce(ready([category])).mockReturnValueOnce(categories.request)
    mount()
    await flush()
    const create = () => root.querySelector<HTMLButtonElement>(".forum-account .primary")!
    expect(create().disabled).toBe(true)
    categories.resolve([{ ...category, canCreate: false }])
    await flush()
    expect(create().disabled).toBe(true)
  })

  it("sends only the confirmed masked draft once and keeps it through a failed attempt", async () => {
    api.ForumAccount.mockReturnValueOnce(ready(account(21)))
    api.ForumCategories.mockImplementation(() =>
      ready([category, { ...category, id: 8, name: "Hidden", canCreate: false }]),
    )
    const first = pending()
    api.ForumPublish.mockImplementationOnce(() =>
      failed("forum/unavailable private diagnostics"),
    ).mockReturnValueOnce(first.request)
    mount()
    await flush()
    click("发帖")
    expect(dialog().textContent).not.toContain("Hidden")
    enter("input", "New token=test-secret")
    enter("textarea", 'Example password=test-example\n<img src="https://invalid/">')
    enter("select", "7")
    click("核对内容", dialog())
    expect(api.ForumPublish).not.toHaveBeenCalled()
    expect(dialog().textContent).not.toContain("test-secret")
    expect(dialog().textContent).not.toContain("test-example")
    expect(dialog().querySelector("img")).toBeNull()
    click("确认发布", dialog())
    await flush()
    expect(api.ForumPublish).toHaveBeenCalledWith(
      {
        owner: 21,
        title: "New token=••••••",
        raw: 'Example password=••••••\n<img src="https://invalid/">',
        categoryId: 7,
        topicId: 0,
        replyTo: 0,
      },
      true,
    )
    expect(dialog().textContent).toContain("核对后再试")
    expect(dialog().textContent).not.toContain("private diagnostics")
    click("编辑", dialog())
    expect(dialog().querySelector("textarea")!.value).toContain("Example")
    dialog().close()
    click("发帖")
    expect(dialog().querySelector("textarea")!.value).toContain("Example password=••••••")
    click("核对内容", dialog())
    click("确认发布", dialog())
    dialog().querySelector<HTMLButtonElement>(".actions .primary")!.click()
    expect(api.ForumPublish).toHaveBeenCalledTimes(2)
    first.resolve({ topicId: 13, post: post(1) })
    await flush()
    expect(api.ForumTopic).toHaveBeenCalledWith(13)
    click("返回列表")
    click("发帖")
    expect(dialog().querySelector("textarea")!.value).toBe("")
  })

  it("keeps unsent drafts with the account they were written for", async () => {
    api.ForumAccount.mockReturnValueOnce(ready(account(100))).mockReturnValueOnce(ready(account(101)))
    mount()
    await flush()
    click("发帖")
    enter("textarea", "private draft")
    dialog().close()
    root.querySelector<HTMLButtonElement>(".icon-button")!.click()
    await flush()
    click("发帖")
    expect(dialog().querySelector("textarea")!.value).toBe("")
  })

  it("posts a reply to the post number and distinguishes moderation from a new visible post", async () => {
    api.ForumAccount.mockReturnValueOnce(ready(account(23)))
    api.ForumTopic.mockReturnValueOnce(
      ready({ topic: topic(1), canReply: true, posts: [post(8)], stream: [8], chunkSize: 1 }),
    )
    api.ForumPublish.mockReturnValueOnce(ready({ queued: true })).mockReturnValueOnce(
      ready({ topicId: 1, post: post(9) }),
    )
    api.ForumTopicAt.mockReturnValueOnce(
      ready({ topic: topic(1), posts: [post(9)], stream: [8, 9], chunkSize: 1 }),
    )
    mount()
    await flush()
    root.querySelector<HTMLButtonElement>(".forum-topic")!.click()
    await flush()
    click("回复 #15")
    enter("textarea", "Hello")
    click("核对内容", dialog())
    click("确认发布", dialog())
    await flush()
    expect(api.ForumPublish).toHaveBeenCalledWith(
      {
        owner: 23,
        raw: "Hello",
        categoryId: 0,
        replyTo: 15,
        topicId: 1,
        title: "",
      },
      true,
    )
    expect(root.textContent).toContain("已提交，审核后可见")
    expect(api.ForumTopicAt).not.toHaveBeenCalled()
    click("回复话题")
    enter("textarea", "Thanks")
    click("核对内容", dialog())
    click("确认发布", dialog())
    await flush()
    expect(api.ForumTopicAt).toHaveBeenCalledWith(1, 17)
    expect(posts()).toEqual(["Post-9"])
  })

  it("uses server actions and re-reads like state before enabling unlike", async () => {
    api.ForumAccount.mockReturnValueOnce(ready(account(26)))
    const p = { ...post(5), canLike: true }
    api.ForumTopic.mockReturnValueOnce(
      ready({ topic: topic(1), posts: [p, post(6)], stream: [5, 6], chunkSize: 2 }),
    )
    const ack = pending()
    api.ForumLike.mockReturnValueOnce(ack.request).mockReturnValueOnce(ready(null))
    api.ForumPosts.mockReturnValueOnce(
      ready([{ ...p, liked: true, likes: 1, canUnlike: true }]),
    ).mockReturnValueOnce(ready([p]))
    mount()
    await flush()
    root.querySelector<HTMLButtonElement>(".forum-topic")!.click()
    await flush()
    expect(root.querySelectorAll(".forum-post button")).toHaveLength(1)
    click("点赞")
    expect(api.ForumPosts).not.toHaveBeenCalled()
    ack.resolve(null)
    await flush()
    expect(api.ForumPosts).toHaveBeenCalledWith(1, [5])
    click("取消点赞")
    await flush()
    expect(api.ForumLike.mock.calls).toEqual([
      [26, 5, true],
      [26, 5, false],
    ])
    expect(root.querySelector(".forum-post button")!.textContent).toBe("点赞")
  })

  it("only re-reads the post when a like was not acknowledged", async () => {
    api.ForumAccount.mockReturnValueOnce(ready(account(27)))
    const p = { ...post(5), canLike: true }
    api.ForumTopic.mockReturnValueOnce(ready({ topic: topic(1), posts: [p], stream: [5], chunkSize: 1 }))
    api.ForumLike.mockImplementationOnce(() => failed("forum/unavailable"))
    api.ForumPosts.mockReturnValueOnce(ready([{ ...p, liked: true, canUnlike: true }]))
    mount()
    await flush()
    root.querySelector<HTMLButtonElement>(".forum-topic")!.click()
    await flush()
    click("点赞")
    await flush()
    expect(root.textContent).toContain("核对后再试")
    click("刷新")
    await flush()
    expect(api.ForumLike).toHaveBeenCalledOnce()
    expect(root.querySelector(".forum-post button")!.textContent).toBe("取消点赞")
  })
})

describe("forum notifications", () => {
  const notice = { id: 12, read: false, actor: "speaker", title: "Hola", type: 2, topicId: 1, postNumber: 7 }
  const badge = { ...notice, id: 15, type: 12, topicId: 0, badgeName: "<img onerror=bad>" }

  beforeEach(() => {
    api.ForumAccount.mockReturnValueOnce(ready(account(81)))
    api.ForumNotifications.mockImplementation(() =>
      ready({ items: [notice, badge].map(n => ({ ...n })), hasMore: true }),
    )
  })

  it("preserves rows on load failure, retries explicitly and marks all read for the displayed account", async () => {
    mount()
    await flush()
    click("通知，2 条未读")
    await flush()
    expect(dialog().textContent).toContain("speaker 回复了你")
    expect(dialog().querySelector("img")).toBeNull()
    api.ForumNotifications.mockImplementationOnce(() => failed("forum/rate-limited"))
    click("加载更多", dialog())
    await flush()
    expect(dialog().querySelectorAll(".forum-topic")).toHaveLength(2)
    expect(api.ForumNotifications.mock.calls).toEqual([[0], [2]])
    api.ForumNotifications.mockReturnValueOnce(ready({ items: [badge, { ...notice, id: 17 }], hasMore: false }))
    click("重试", dialog())
    await flush()
    expect(api.ForumNotifications).toHaveBeenLastCalledWith(2)
    expect(dialog().querySelectorAll(".forum-topic")).toHaveLength(3)
    api.ForumMarkRead.mockImplementationOnce(() => failed("forum/account-changed"))
    click("全部已读", dialog())
    await flush()
    expect(dialog().textContent).toContain("账号已变更")
    expect(dialog().querySelectorAll(".forum-badge")).toHaveLength(3)
    api.ForumMarkRead.mockReturnValueOnce(ready(null))
    click("全部已读", dialog())
    await flush()
    expect(api.ForumMarkRead).toHaveBeenLastCalledWith(81, 0)
    expect(dialog().querySelectorAll(".forum-badge")).toHaveLength(0)
    expect(root.textContent).not.toContain("2 条未读")
  })

  it("opens a numbered notification and pages both ways without losing preceding posts or duplicating the anchor", async () => {
    api.ForumMarkRead.mockReturnValueOnce(ready(null))
    api.ForumTopicAt.mockReturnValueOnce(
      ready({
        topic: topic(1),
        posts: [post(1), post(5), post(4)],
        stream: [1, 2, 3, 4, 5, 5, 6],
        chunkSize: 2,
      }),
    )
    mount()
    await flush()
    click("通知，2 条未读")
    await flush()
    dialog().querySelector<HTMLButtonElement>(".forum-topic")!.click()
    await flush()
    expect(api.ForumMarkRead).toHaveBeenCalledWith(81, 12)
    expect(api.ForumTopicAt).toHaveBeenCalledWith(1, 7)
    expect(posts()).toEqual(["Post-4", "Post-5"])
    expect(root.querySelector(".forum-match")?.textContent).toContain("Post-4")
    expect(api.ForumPosts).not.toHaveBeenCalled()
    api.ForumPosts.mockReturnValueOnce(ready([post(3), post(2)])).mockReturnValueOnce(ready([post(6)]))
    click("加载更早回复")
    await flush()
    click("加载更早回复")
    await flush()
    click("加载更多回复")
    await flush()
    expect(api.ForumPosts.mock.calls).toEqual([
      [1, [2, 3]],
      [1, [6]],
    ])
    expect(posts()).toEqual(["Post-1", "Post-2", "Post-3", "Post-4", "Post-5", "Post-6"])
    click("返回列表")
    expect(root.textContent).toContain("1 条未读")
  })

  it("ignores a pending notification after its dialog closes", async () => {
    const task = pending()
    api.ForumMarkRead.mockReturnValueOnce(task.request)
    mount()
    await flush()
    click("通知，2 条未读")
    await flush()
    dialog().querySelector<HTMLButtonElement>(".forum-topic")!.click()
    dialog().close()
    task.resolve(null)
    await flush()
    expect(api.ForumTopicAt).not.toHaveBeenCalled()
    expect(list()).toEqual(["Topic 1", "Topic 2"])
  })
})
