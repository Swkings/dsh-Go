// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage, tr } from "../i18n"
import type { ToolContext } from "../shell"
import { mountHostPlugins } from "./hostPlugins"
import { catalog, label } from "./pluginCatalog"
import { pluginMarket } from "./pluginMarket"
import { marketDetails } from "./pluginMarketDetails"

const { service, connection, clipboard } = vi.hoisted(() => ({
  service: {
    ReadHostPlugins: vi.fn(),
    OpenCommunityLink: vi.fn(),
    SetHostPlugin: vi.fn(),
    PreviewPluginArchive: vi.fn(),
  },
  connection: vi.fn(),
  clipboard: vi.fn(),
}))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: { promptConnection: connection }, subscribe: () => vi.fn() }))
const open = vi.fn(),
  usePrompt = vi.fn(),
  notify = vi.fn()
const mod = catalog.get("@liustack/modsearch")!
const host = { name: mod.name, installed: true, version: "1.0.0", enabled: true }
const root = document.createElement("main")
let dispose: ReturnType<typeof pluginMarket.mount>
const tick = () => new Promise(resolve => setTimeout(resolve, 0))
const entries = () => Array.from(root.querySelectorAll<HTMLButtonElement>(".market-entry"))
const choose = (text: string) => Array.from(document.querySelectorAll("button")).find(b => b.textContent === text)!
const dialog = () => document.querySelector("dialog")!
const lookup = (text: string) => {
  const input = root.querySelector("input")!
  input.value = text
  input.dispatchEvent(new Event("input"))
}
function mount(connected = false) {
  dispose?.()
  root.replaceChildren()
  dispose = pluginMarket.mount(root, {
    connected,
    open,
    usePrompt,
    notify,
    host: "Fixture",
  } as unknown as ToolContext)
}
function enter(connected = false) {
  mount(connected)
  choose(tr("我已阅读，进入市场")).click()
}
beforeEach(async () => {
  vi.resetAllMocks()
  localStorage.clear()
  await applyLanguage("zh")
  connection.mockResolvedValue("generation")
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  Object.defineProperty(navigator, "clipboard", { configurable: true, value: { writeText: clipboard } })
  document.body.replaceChildren(root)
})
afterEach(() => {
  dispose?.()
  dispose = undefined
  document.body.replaceChildren()
  expect(service.SetHostPlugin).not.toHaveBeenCalled()
})

it("首次拒绝不展示目录，主动同意后可重进，断线可浏览且不请求主机或加载外部资源", () => {
  mount()
  expect(dialog().textContent).toContain("插件市场风险提示与免责声明")
  choose("暂不进入").click()
  expect(entries()).toHaveLength(0)
  choose("进入插件市场").click()
  choose("我已阅读，进入市场").click()
  mount()
  expect(dialog()).toBeNull()
  expect(entries()).toHaveLength(catalog.size)
  expect(choose("问 AI")).toBeUndefined()
  expect(choose("核对主机版本")).toBeUndefined()
  expect(service.ReadHostPlugins).not.toHaveBeenCalled()
  expect(connection).not.toHaveBeenCalled()
  expect(document.querySelector("a,img,iframe,script")).toBeNull()
})

it("按分类、多个标签和官方范围筛选，保留其他分类下已选的标签，支持清除", () => {
  enter()
  const [source, category] = root.querySelectorAll("select")
  category.value = "media"
  category.dispatchEvent(new Event("change"))
  const chip = (id: string) => root.querySelector<HTMLButtonElement>('button[value="' + id + '"]')!
  chip("image").click()
  chip("video").click()
  expect(entries().map(b => b.textContent)).toHaveLength(1)
  expect(entries()[0].textContent).toContain("@ccch1mneyyy/dsh-media")
  source.value = "official"
  source.dispatchEvent(new Event("change"))
  expect(entries()[0].textContent).toContain("官方")
  category.value = "tools"
  category.dispatchEvent(new Event("change"))
  expect(chip("image").hidden).toBe(false)
  expect(chip("image").getAttribute("aria-pressed")).toBe("true")
  expect(root.textContent).toContain("没有匹配的插件")
  choose("清除筛选").click()
  expect(entries()).toHaveLength(catalog.size)
  expect(document.activeElement).toBe(root.querySelector("input"))
})

it("详情只显示核对过的版本与链接，复制精确版本不执行、不导航、不写对话", async () => {
  enter()
  lookup("modsearch Web 搜索")
  expect(entries()).toHaveLength(1)
  entries()[0].click()
  const spec = mod.name + "@" + mod.version
  expect(dialog().textContent).toContain(spec)
  expect(dialog().textContent).toContain("标签不代表兼容性")
  choose("复制名称和版本").click()
  await tick()
  expect(clipboard).toHaveBeenCalledExactlyOnceWith(spec)
  expect(service.OpenCommunityLink).not.toHaveBeenCalled()
  expect(open).not.toHaveBeenCalled()
  expect(usePrompt).not.toHaveBeenCalled()
  dialog().close()
  const unsafe = marketDetails(
    { ...mod, homepage: "https://bad@example.org/path", summary: { zh: "<img src=x>", en: "description" } },
    {} as ToolContext,
  )
  expect(unsafe.textContent).toContain("<img src=x>")
  expect(unsafe.textContent).not.toContain("example.org")
  expect(unsafe.querySelector("img")).toBeNull()
  unsafe.close()
})

it("用户主动按主机比对，缺少条目的撤回版本仍警告，重复名称不猜测版本", async () => {
  const read = service.ReadHostPlugins
  read.mockResolvedValueOnce({
    items: [
      { ...host, issue: "unsupported-platform" },
      { name: "dsh-go-purge", version: "0.4.18", installed: true },
    ],
  })
  enter(true)
  lookup(mod.name)
  expect(read).not.toHaveBeenCalled()
  choose("核对主机版本").click()
  await tick()
  expect(read).toHaveBeenCalledExactlyOnceWith("generation", true)
  expect(root.textContent).toContain("dsh-go-purge@0.4.18")
  expect(root.textContent).toContain("此版本已下架，建议卸载")
  expect(entries()[0].textContent).toContain("有更新")
  entries()[0].click()
  expect(dialog().textContent).toContain("主机报告不支持此平台")
  dialog().close()
  read.mockResolvedValueOnce({ items: [host, { ...host, version: "2.0.0" }] })
  choose("核对主机版本").click()
  await tick()
  expect(entries()[0].textContent).toContain("多个同名插件包")
  expect(root.textContent).not.toContain("1.0.0")
  choose("管理插件").click()
  expect(open).toHaveBeenCalledExactlyOnceWith("plugins")
})

it("主机更换时舍弃旧的版本核对，连接错误不暴露原始内容", async () => {
  enter(true)
  connection.mockResolvedValueOnce("generation").mockResolvedValue("other")
  service.ReadHostPlugins.mockResolvedValue({ items: [host] })
  lookup(mod.name)
  choose("核对主机版本").click()
  await tick()
  expect(root.textContent).not.toContain("1.0.0")
  expect(root.textContent).toContain("没能读取插件")
  choose("核对主机版本").click()
  await tick()
  expect(service.ReadHostPlugins).toHaveBeenCalledOnce()
  connection.mockRejectedValueOnce(new Error("private"))
  choose("核对主机版本").click()
  await tick()
  expect(root.textContent).not.toContain("private")
})

it("通过指南明确确认加入草稿，不夹带选中插件、搜索词和主机详情", async () => {
  enter(true)
  lookup("private-query")
  choose("问 AI").click()
  await vi.dynamicImportSettled()
  expect(dialog().querySelector("textarea")!.value).toBe("插件能做什么？装第三方插件要注意什么？")
  expect(usePrompt).not.toHaveBeenCalled()
  choose("加入草稿").click()
  expect(usePrompt).toHaveBeenCalledOnce()
  const text = usePrompt.mock.calls[0][0]
  expect(text).toContain("请根据下面的 DSH Go 指南回答问题。")
  expect(text).toContain("插件装在当前主机上")
  expect(text).not.toMatch(/private-query|Fixture|install_bundle/)
})

const notices = import.meta.glob<string>("../../../app/lib/l10n/parts/market_*.arb", {
  query: "?raw",
  import: "default",
  eager: true,
})
it.each(["zh", "en", "es", "ja", "ko", "ru"])("风险提示沿用对应语言，元数据回落与旧版一致 %s", async lang => {
  await applyLanguage(lang)
  mount()
  const source = JSON.parse(notices["../../../app/lib/l10n/parts/market_" + lang + ".arb"])
  expect(dialog().textContent).toContain(source.marketDisclaimerBody)
  choose(source.marketDisclaimerAccept).click()
  expect(root.querySelector(".market-archive summary")!.textContent).toBe(tr("检查本地插件包"))
  lookup(mod.name)
  expect(entries()[0].textContent).toContain(label(mod.title))
  expect(entries()[0].textContent).toContain(lang === "zh" ? mod.title.zh : mod.title.en)
})

it("插件包管理提供市场入口，已撤回版本即使从目录移除仍明确警告", async () => {
  service.ReadHostPlugins.mockResolvedValue({
    items: [{ name: "dsh-go-purge", version: "0.4.18", installed: true, enabled: false }],
  })
  const view = mountHostPlugins(root, { open } as unknown as ToolContext, {
    kind: "bundle",
    search: document.createElement("input"),
  })
  dispose = () => view.close()
  await tick()
  expect(root.querySelector(".tool-card")?.textContent).toContain("此版本已下架，建议卸载")
  choose("插件市场").click()
  expect(open).toHaveBeenCalledExactlyOnceWith("plugin-market")
})
it("离开市场时关闭弹窗并丢弃迟到的核对结果", async () => {
  let resolve!: (snapshot: unknown) => void
  service.ReadHostPlugins.mockImplementationOnce(() => new Promise(r => (resolve = r)))
  enter(true)
  choose("核对主机版本").click()
  await tick()
  dispose?.()
  root.replaceChildren()
  resolve({ items: [host] })
  await tick()
  expect(root.textContent).toBe("")
  mount()
  entries()[0].click()
  expect(dialog().open).toBe(true)
  dispose?.()
  expect(dialog()).toBeNull()
})

function inspectFile() {
  const panel = root.querySelector<HTMLDetailsElement>(".market-archive")!
  panel.open = true
  const pick = panel.querySelector("button")!
  expect(pick.textContent).toBe("选择 .tgz 文件")
  pick.click()
  return { panel, pick }
}

it("离线预检不联系主机，识别已下架版本，取消选择和收起清空上次结果", async () => {
  const file = service.PreviewPluginArchive
  file.mockResolvedValue({ name: "dsh-go-purge", version: "0.4.18", installScripts: true, source: "private" })
  enter()
  expect(file).not.toHaveBeenCalled()
  const { panel, pick } = inspectFile()
  expect(pick.disabled).toBe(true)
  await tick()
  expect(file).toHaveBeenCalledExactlyOnceWith()
  expect(panel.textContent).toContain("dsh-go-purge@0.4.18")
  expect(panel.textContent).toContain("此版本已下架，请勿安装")
  expect(panel.textContent).toContain("根清单声明了安装脚本")
  expect(panel.textContent).not.toContain("private")
  file.mockResolvedValueOnce(null)
  pick.click()
  await tick()
  expect(panel.querySelector('[role="status"]')!.textContent).toBe("")
  pick.click()
  await tick()
  panel.open = false
  await tick()
  expect(panel.textContent).not.toContain("dsh-go-purge")
  expect(connection).not.toHaveBeenCalled()
  expect(service.ReadHostPlugins).not.toHaveBeenCalled()
  expect(service.OpenCommunityLink).not.toHaveBeenCalled()
  expect(usePrompt).not.toHaveBeenCalled()
})

it("仅在用户核对时读取整个主机列表，识别本地同名冲突和缺失，连接变化后不保留旧判断", async () => {
  const name = "local-package"
  service.PreviewPluginArchive.mockResolvedValue({ name, version: "2.1.0", installScripts: false })
  const read = service.ReadHostPlugins
  const listed = { name, installed: false, enabled: false, archiveConflict: true }
  read.mockResolvedValueOnce({ items: [listed] })
    .mockResolvedValueOnce({ items: [{ ...listed, archiveConflict: false }] })
    .mockResolvedValueOnce({ items: [listed, listed] })
    .mockResolvedValueOnce({ items: [] })
  enter(true)
  const { panel } = inspectFile()
  await tick()
  expect(panel.textContent).toContain("根清单未声明安装脚本")
  expect(panel.textContent).toContain("尚未核对主机")
  expect(read).not.toHaveBeenCalled()
  for (const message of ["主机已占用此包名", "插件包缺失", "多个同名插件包", "主机未列出"]) {
    choose("核对主机版本").click()
    await tick()
    expect(panel.textContent).toContain(message)
  }
  connection.mockResolvedValue("another host")
  choose("核对主机版本").click()
  await tick()
  expect(panel.textContent).toContain("尚未核对主机")
  expect(read.mock.calls).toEqual(Array(4).fill(["generation", true]))
})

it("预检失败仅显示稳定提示，切页忽略晚到的选择结果", async () => {
  const file = service.PreviewPluginArchive
  file.mockRejectedValueOnce(new Error("plugin-archive/too-large"))
    .mockRejectedValueOnce(new Error("private path"))
    .mockResolvedValueOnce({ name: "late", version: "1.2.3" })
  enter()
  const { panel, pick } = inspectFile()
  await tick()
  expect(panel.textContent).toContain("128 KiB")
  pick.click()
  await tick()
  expect(panel.textContent).toContain("无法预览此文件")
  expect(panel.textContent).not.toContain("private")
  pick.click()
  mount(true)
  await tick()
  expect(panel.textContent).not.toContain("late@")
  expect(root.textContent).not.toContain("late@")
})
