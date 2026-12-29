// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import jsQR from "jsqr"
import type { ToolContext } from "../shell"
import { community } from "./community"
import { localFeed, parseFeed, webLink } from "./communityFeed"

const { read, open, navigate, clipboard, usePrompt } = vi.hoisted(() => ({
  read: vi.fn(),
  open: vi.fn(),
  navigate: vi.fn(),
  clipboard: vi.fn(),
  usePrompt: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({
  CommunityFeed: read,
  OpenCommunityLink: open,
}))
vi.mock("../api", () => ({ api: {} }))

let dispose: void | (() => void)
let root: HTMLElement
const sample = {
  schema: 1,
  revision: 8,
  tagline: "本地测试",
  prompts: [{ title: "读懂报错", prompt: "  请解释下面的报错：  \n\n" }],
  plugins: [{ name: "@liustack/modsearch" }, { name: "not-in-market" }],
  groups: [{ title: "交流群", kind: "qq", copy: "12345", url: "https://example.org/group" }],
  updates: [{ title: "消息", date: "2026-10-02" }],
}

beforeEach(() => {
  vi.useFakeTimers()
  localStorage.clear()
  vi.resetAllMocks()
  read.mockRejectedValue(new Error("offline"))
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: clipboard } })
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
})
afterEach(() => {
  dispose?.()
  localStorage.clear()
  document.body.replaceChildren()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

async function mount(connected = false) {
  dispose?.()
  root = document.createElement("section")
  document.body.replaceChildren(root)
  dispose = community.mount(root, {
    connected,
    usePrompt,
    open: navigate,
    notify: vi.fn(),
  } as unknown as ToolContext)
  await vi.advanceTimersByTimeAsync(0)
}
function click(label: string) {
  const b = Array.from(document.querySelectorAll("button")).find(
    b => b.textContent?.includes(label) || b.getAttribute("aria-label") === label,
  )
  expect(b, label).toBeDefined()
  b!.click()
}

it("校验原版 feed 版本、分区上限和多行提示，过滤非 HTTPS 外链、伪协议二维码和无效条目", () => {
  for (const bad of [
    null,
    {},
    { schema: 2, revision: 1 },
    { schema: 1, revision: -1 },
    { schema: 1, revision: 1.5 },
  ])
    expect(parseFeed(bad)).toBeUndefined()
  const parsed = parseFeed({
    ...sample,
    groups: [
      { title: "空" },
      { title: "错", url: "javascript:alert(1)" },
      { title: "错", qr: "http://example.org/" },
      { title: "错", qr: "data:text/plain,hello" },
      { title: "普通文字", qr: "请搜索 12345" },
    ],
    plugins: [{ name: "../other" }, { name: "@scope/ok-name" }],
    updates: [{ date: "not a date", title: "错" }, ...Array(70).fill(sample.updates[0])],
  })!
  expect(parsed.groups.map(g => g.title)).toEqual(["普通文字"])
  expect(parsed.plugins.map(p => p.name)).toEqual(["@scope/ok-name"])
  expect(parsed.updates).toHaveLength(49)
  expect(parsed.prompts[0].prompt).toBe("请解释下面的报错：\n\n")
  for (const bad of [
    "http://example.org",
    "file:///doc",
    "//example.org",
    "https://user@example.org",
    "https:///path",
    "https://example.org/\nmore",
    "dshgo://pair",
  ])
    expect(webLink(bad)).toBeUndefined()
})

it("离线有六条随包提示词，仅显示已填写的群组，可以复制原文，不尝试发送", async () => {
  await mount()
  expect(read.mock.calls.map(args => args[0])).toEqual(["github", "jsdelivr", "fastly"])
  expect(localFeed().feed.prompts).toHaveLength(6)
  expect(root.textContent).toContain("问题反馈")
  expect(root.textContent).not.toContain("QQ 交流群")
  expect(root.textContent).toContain("已保留当前内容")
  click("读懂报错")
  expect(document.querySelector("dialog")?.textContent).toContain("连接主机后可填入新对话。")
  expect(document.querySelector("dialog button.primary")).toBeNull()
  click("复制")
  expect(clipboard).toHaveBeenCalledWith(expect.stringMatching(/报错如下：\n\n$/))
  expect(usePrompt).not.toHaveBeenCalled()
  expect(open).not.toHaveBeenCalled()
})

it("连接时先预览再填草稿，保留粘贴位置；远端文本不插入 HTML", async () => {
  read.mockResolvedValueOnce(JSON.stringify({ ...sample, tagline: "<img src=x onerror=alert(1)>" }))
  await mount(true)
  expect(root.querySelector("img")).toBeNull()
  click("读懂报错")
  expect(usePrompt).not.toHaveBeenCalled()
  click("填入新对话")
  expect(usePrompt).toHaveBeenCalledOnce()
  expect(usePrompt).toHaveBeenCalledWith("请解释下面的报错：\n\n")
  expect(document.querySelector("dialog")).toBeNull()
})

it("论坛仅在用户点击后通过应用内导航打开", async () => {
  await mount()
  expect(navigate).not.toHaveBeenCalled()
  click("社区论坛")
  expect(navigate).toHaveBeenCalledWith("forum")
  expect(open).not.toHaveBeenCalled()
})

it("群组链接只在主动打开时交给系统，二维码取 HTTPS 地址，群号单独复制", async () => {
  const write = vi.fn()
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({
    clearRect: vi.fn(),
    createImageData: (width: number, height: number) => ({ data: new Uint8ClampedArray(width * height * 4) }),
    putImageData: write,
  } as unknown as CanvasRenderingContext2D)
  read.mockResolvedValueOnce(JSON.stringify(sample))
  await mount()
  click("交流群")
  await vi.advanceTimersByTimeAsync(0)
  const canvas = document.querySelector("canvas")!
  expect(canvas.style.width).toBe("")
  expect(jsQR(write.mock.calls[0][0].data, canvas.width, canvas.height)?.data).toBe("https://example.org/group")
  expect(open).not.toHaveBeenCalled()
  click("复制群号")
  expect(clipboard).toHaveBeenCalledWith("12345")
  click("打开 example.org")
  expect(open).toHaveBeenCalledWith("https://example.org/group")
})

it("推荐仅匹配真实市场条目，打开版本对应详情，不执行安装", async () => {
  read.mockResolvedValueOnce(
    JSON.stringify({ ...sample, plugins: [...sample.plugins, { name: "@liustack/modsearch", note: "重复推荐" }] }),
  )
  await mount()
  expect(root.textContent).not.toContain("not-in-market")
  expect(root.textContent).not.toContain("重复推荐")
  click("插件市场")
  expect(navigate).toHaveBeenCalledWith("plugin-market")
  click("联网搜索")
  expect(document.querySelector("dialog")?.textContent).toContain("插件市场风险提示与免责声明")
  click("暂不进入")
  expect(document.querySelector("dialog")).toBeNull()
  expect(open).not.toHaveBeenCalled()
  click("联网搜索")
  click("我已阅读，进入市场")
  expect(document.querySelector("dialog")?.textContent).toContain("@liustack/modsearch")
  click("复制包名")
  expect(clipboard).toHaveBeenCalledWith("@liustack/modsearch")
  click("打开 www.npmjs.com")
  expect(open).toHaveBeenCalledWith(
    expect.stringMatching(/^https:\/\/www.npmjs.com\/package\/@liustack\/modsearch\/v\//),
  )
})

it("异常源切换、六小时缓存、上次成功源优先和拒绝旧版覆盖", async () => {
  read.mockResolvedValueOnce("<html>").mockResolvedValueOnce(JSON.stringify(sample))
  await mount()
  expect(read).toHaveBeenCalledTimes(2)
  expect(root.textContent).toContain("本地测试")
  await vi.advanceTimersByTimeAsync(6 * 3600_000 - 1)
  await mount()
  expect(root.textContent).toContain("本地缓存")
  expect(read).toHaveBeenCalledTimes(2)
  await vi.advanceTimersByTimeAsync(1)
  read.mockResolvedValueOnce(JSON.stringify({ ...sample, revision: 7, tagline: "过期" }))
  await mount()
  expect(read).toHaveBeenCalledTimes(3)
  expect(read).toHaveBeenLastCalledWith("jsdelivr")
  expect(root.textContent).toContain("本地测试")
  expect(localFeed().feed.revision).toBe(8)
  read.mockResolvedValueOnce(JSON.stringify({ ...sample, revision: 9, tagline: "新数据" }))
  click("刷新")
  await vi.advanceTimersByTimeAsync(0)
  expect(root.textContent).toContain("新数据")
  expect(localFeed().feed.revision).toBe(9)
})

it("卸载时取消在途请求，迟到结果不写缓存，也不切换其他源", async () => {
  const cancel = vi.fn()
  let finish!: (value: string) => void
  const pending = new Promise<string>(resolve => {
    finish = resolve
  })
  read.mockReturnValueOnce(Object.assign(pending, { cancel }))
  await mount()
  expect(root.textContent).toContain("整理周报")
  dispose?.()
  expect(cancel).toHaveBeenCalledOnce()
  finish(JSON.stringify(sample))
  await vi.advanceTimersByTimeAsync(0)
  expect(localFeed().origin).toBe("bundled")
  expect(read).toHaveBeenCalledOnce()
})

it("缓存不可写时仍可使用新内容，清楚提示未保存", async () => {
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw new Error("quota")
  })
  read.mockResolvedValueOnce(JSON.stringify(sample))
  await mount()
  expect(root.textContent).toContain("本地测试")
  expect(root.textContent).toContain("本机未能保存缓存")
})
