// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import type { ToolContext } from "../shell"
import { files } from "./workspaceFiles"

const { call, image, save, subscribe } = vi.hoisted(() => ({
  call: vi.fn(),
  image: vi.fn(),
  save: vi.fn(),
  subscribe: vi.fn(() => vi.fn()) as ReturnType<typeof vi.fn>,
}))

vi.mock("@wailsio/runtime", () => ({ System: { IsMobile: () => false } }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({
  Tool: call,
  PreviewImage: image,
  DownloadFile: save,
}))
vi.mock("../api", () => ({
  subscribe,
  api: { sessions: async () => [{ sessionId: "first" }, { sessionId: "second" }] },
}))

function deferred() {
  let resolve!: (data: unknown) => void
  const request = Object.assign(
    new Promise(done => {
      resolve = done
    }),
    { cancel: vi.fn() },
  )
  return { resolve, request }
}

function tick(ms = 0) {
  return vi.advanceTimersByTimeAsync(ms)
}

function frame(kind = "ready", absent = false) {
  subscribe.mock.calls.at(-1)![2]({ kind, change: { absent } })
}

function select(value: string) {
  const picker = root.querySelector("select")!
  picker.value = value
  picker.dispatchEvent(new Event("change"))
}

function input(text: string) {
  search.value = text
  search.dispatchEvent(new Event("input"))
}

function click(label: string) {
  const b = Array.from(root.querySelectorAll("button")).find(node => node.textContent === label)
  expect(b, label).toBeDefined()
  b!.click()
}

const dir = {
  entries: [
    { type: "file", name: "main.ts" },
    { type: "directory", name: "src" },
  ],
}
const page = { text: "a", lines: 1, eof: false, version: "1" }
let root: HTMLElement, search: HTMLInputElement, dispose: () => void

beforeEach(async () => {
  vi.useFakeTimers()
  call.mockReset().mockResolvedValue({ entries: [] })
  image.mockReset()
  save.mockReset()
  subscribe.mockClear()
  root = document.createElement("div")
  document.body.append(root)
  dispose = files.mount(root, { notify: vi.fn() } as unknown as ToolContext)!
  await tick()
  search = root.querySelector("input")!
  select("first")
})

afterEach(() => {
  dispose()
  document.body.replaceChildren()
  vi.useRealTimers()
})

it("就绪后首次加载，目录置前，按自然序排序，目录的删除事件只刷新列表", async () => {
  call.mockResolvedValueOnce({
    entries: [...dir.entries, { type: "file", name: "10" }, { type: "file", name: "2" }],
    truncated: true,
  })
  expect(subscribe.mock.calls[0].slice(0, 2)).toEqual([
    "workspaceFiles/changes",
    { workspaceFileScopeId: "first", path: "." },
  ])
  await tick(599)
  expect(call).not.toHaveBeenCalled()
  frame()
  await tick()
  expect(root.textContent).toContain("实时更新")
  expect([...root.querySelectorAll(".file-row")].map(b => b.textContent)).toEqual(["src", "2", "10", "main.ts"])
  expect(root.textContent).toContain("主机仅返回了部分文件")
  frame("change", true)
  await tick(150)
  frame("change")
  await tick(249)
  expect(call).toHaveBeenCalledTimes(1)
  await tick(1)
  expect(call).toHaveBeenCalledTimes(2)
  expect(root.textContent).toContain("空目录")
})

it("600ms 超时后可浏览，迟到的就绪事件和断线重连均刷新，正常结束后可重新订阅", async () => {
  await tick(600)
  expect(root.textContent).toContain("手动刷新")
  expect(call).toHaveBeenCalledTimes(1)
  frame()
  await tick(250)
  frame()
  await tick(250)
  expect(call).toHaveBeenCalledTimes(3)
  subscribe.mock.calls[0][5]()
  expect(root.textContent).toContain("手动刷新")
  click("刷新")
  subscribe.mock.calls[1][3]("workspace-file/watch-unsupported")
  await tick()
  expect(call).toHaveBeenCalledTimes(4)
  expect(root.textContent).toContain("空目录")
  expect(root.textContent).not.toContain("实时更新")
})

it("慢请求期间合并多次变化，保持最多一次在途和一次等待", async () => {
  const first = deferred()
  call.mockReturnValueOnce(first.request).mockResolvedValueOnce(dir)
  frame()
  for (let n = 0; n < 3; n++) {
    frame("change")
    await tick(250)
  }
  expect(call).toHaveBeenCalledTimes(1)
  first.resolve({ entries: [] })
  await tick()
  expect(call).toHaveBeenCalledTimes(2)
  expect(root.textContent).toContain("main.ts")
})

it("自动刷新后键盘焦点留在原文件，越界路径不进入列表", async () => {
  call.mockResolvedValueOnce(dir).mockResolvedValueOnce({
    entries: [...dir.entries, { type: "file", name: "added.ts" }, { type: "file", name: "../outside" }],
  })
  frame()
  await tick()
  root.querySelectorAll<HTMLButtonElement>(".file-row")[1].focus()
  frame("change")
  await tick(250)
  expect(root.textContent).toContain("added.ts")
  expect(root.textContent).not.toContain("outside")
  expect(document.activeElement?.textContent).toBe("main.ts")
})

it("输入法提交后防抖，取消旧搜索并保持主机排序，打开命中后按相对路径加载预览", async () => {
  const old = deferred()
  call.mockReturnValueOnce(old.request)
  search.dispatchEvent(new CompositionEvent("compositionstart"))
  input("m")
  await tick(650)
  expect(call).not.toHaveBeenCalled()
  input("ma")
  search.dispatchEvent(new CompositionEvent("compositionend"))
  await tick(179)
  expect(call).not.toHaveBeenCalled()
  await tick(1)
  expect(call).toHaveBeenCalledWith("fileReferences/list", { agentId: "first", query: "ma" })
  call.mockResolvedValueOnce([
    { path: "src/main.ts", kind: "file" },
    { path: "main", kind: "directory" },
    { path: "../bad" },
  ])
  input("main")
  expect(old.request.cancel).toHaveBeenCalledOnce()
  await tick(180)
  old.resolve([{ path: "stale.txt", kind: "file" }])
  await tick()
  expect([...root.querySelectorAll(".file-row")].map(b => b.textContent)).toEqual(["src/main.ts", "main"])
  click("src/main.ts")
  expect(search.value).toBe("")
  expect(subscribe.mock.calls.at(-1)![1]).toEqual({ workspaceFileScopeId: "first", path: "src/main.ts" })
  call.mockResolvedValueOnce(page)
  frame()
  await tick()
  expect(root.querySelector("pre")?.textContent).toBe("a")
  click("另存为")
  expect(save).toHaveBeenCalledWith("first", "src/main.ts")
  click("src")
  frame()
  expect(call).toHaveBeenLastCalledWith("workspaceFiles/list", { workspaceFileScopeId: "first", path: "src" })
})

it("区分无结果、无能力和主机拒绝，回车立即搜索，Escape 返回之前的目录", async () => {
  call.mockResolvedValueOnce([{ kind: "directory", path: "src/sub" }])
  input("sub")
  search.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter" }))
  await tick()
  click("src/sub")
  call.mockResolvedValueOnce([]).mockResolvedValueOnce(null).mockRejectedValueOnce(new Error("denied"))
  input("foo")
  await tick(180)
  expect(root.textContent).toContain("没有匹配的文件或文件夹")
  input("bar")
  await tick(180)
  expect(root.textContent).toContain("此主机暂不支持文件搜索")
  input("baz")
  await tick(180)
  expect(root.textContent).toContain("denied")
  search.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" }))
  frame()
  await tick()
  expect(call).toHaveBeenLastCalledWith("workspaceFiles/list", {
    workspaceFileScopeId: "first",
    path: "src/sub",
  })
})

it("切换会话取消在途目录和搜索，忽略旧订阅事件，卸载清除定时器", async () => {
  const old = deferred(),
    lookup = deferred()
  call.mockReturnValueOnce(old.request).mockReturnValueOnce(lookup.request)
  frame()
  select("second")
  expect(subscribe.mock.results[0].value).toHaveBeenCalledOnce()
  expect(old.request.cancel).toHaveBeenCalledOnce()
  subscribe.mock.calls[0][2]({ kind: "ready" })
  subscribe.mock.calls[0][3]("closed")
  old.resolve(dir)
  await tick(250)
  expect(root.textContent).not.toContain("main.ts")
  input("foo")
  await tick(180)
  expect(call).toHaveBeenLastCalledWith("fileReferences/list", { agentId: "second", query: "foo" })
  select("first")
  expect(search.value).toBe("")
  expect(lookup.request.cancel).toHaveBeenCalledOnce()
  lookup.resolve([{ path: "stale.txt", kind: "file" }])
  input("bar")
  dispose()
  await tick(1000)
  expect(call).toHaveBeenCalledTimes(2)
  expect(root.textContent).not.toContain("stale.txt")
})

it("分页版本变化不会拼接不同文件，实时变化重新从首行开始，删除时隐藏旧预览和下载", async () => {
  call.mockResolvedValueOnce(dir).mockResolvedValueOnce(page)
  frame()
  await tick()
  click("main.ts")
  frame()
  await tick()
  call.mockResolvedValueOnce({ ...page, text: "b", version: "2" })
  click("加载更多")
  await tick()
  expect(call).toHaveBeenLastCalledWith("workspaceFiles/read", {
    workspaceFileScopeId: "first",
    path: "main.ts",
    range: { offset: 2, limit: 500 },
  })
  expect(root.querySelector("pre")?.textContent).toBe("a")
  expect(root.textContent).toContain("文件已变化")
  call.mockResolvedValueOnce({ ...page, text: "new", version: "2", eof: true })
  frame("change")
  await tick(400)
  expect(root.querySelector("pre")?.textContent).toBe("new")
  expect(root.textContent).not.toContain("文件已变化")
  frame("change", true)
  expect(root.querySelector("pre")).toBeNull()
  expect(root.textContent).toContain("文件已移除")
  expect([...root.querySelectorAll("button")].find(b => b.textContent === "另存为")?.hidden).toBe(true)
})

it("文件删除取消图片预览，重新创建后恢复显示，迟到的旧图不会替换新图", async () => {
  const old = deferred()
  image.mockReturnValueOnce(old.request).mockResolvedValueOnce("data:image/png;base64,bmV3")
  call.mockResolvedValueOnce({ entries: [{ name: "cover.png", type: "file" }] })
  frame()
  await tick()
  click("cover.png")
  frame()
  frame("change", true)
  expect(old.request.cancel).toHaveBeenCalledOnce()
  frame("change")
  await tick(400)
  old.resolve("data:image/png;base64,b2xk")
  await tick()
  expect(root.querySelector("img")?.src).toBe("data:image/png;base64,bmV3")
})
