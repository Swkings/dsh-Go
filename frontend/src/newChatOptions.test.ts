// @vitest-environment jsdom
import { beforeEach, expect, it, vi } from "vitest"
import { Draft } from "./composer"
import { NewChatOptions } from "./newChatOptions"

const rpc = vi.hoisted(() => vi.fn())
vi.mock("./api", () => ({ rpc }))
let draft: Draft
let view: NewChatOptions
const changed = vi.fn()
const catalogs = {
  "agentPresets/list": {
    presets: [
      { id: "dsh-go-diagnostics" },
      { id: "standard", name: "Standard", isDefault: true },
      { id: "dsh-go-companion-full" },
      { id: "broken", broken: "private failure" },
      { id: "minimal", name: "Minimal", description: "Tools" },
    ],
  },
  "permissionPresets/catalog": {
    defaultPreset: "workspace-write",
    options: [
      { value: "read-only", name: "Read" },
      { value: "workspace-write", name: "Workspace" },
      { value: "danger-full-access", name: "Extended", description: "Review this choice" },
      { value: "review", name: "Review" },
    ],
  },
  "models/catalog": {
    default: { provider: "first", model: "basic" },
    groups: [
      { id: "first", models: [{ id: "basic" }] },
      { id: "second", models: [{ id: "basic", reasoning: { efforts: [{ id: "high" }, { id: "low" }] } }] },
    ],
  },
}
type Method = keyof typeof catalogs
const field = (name: string) => document.querySelector<HTMLSelectElement>(`dialog select[name="${name}"]`)!
const save = () => document.querySelector<HTMLButtonElement>("dialog .primary")!
const reset = () => document.querySelector<HTMLButtonElement>("dialog .setup-reset")!
const confirm = () => document.querySelector<HTMLInputElement>("dialog input[type=checkbox]")!
const choose = (name: string, value: string) => {
  const select = field(name)
  select.value = value
  expect(select.selectedIndex).toBeGreaterThanOrEqual(0)
  select.dispatchEvent(new Event("change"))
}
async function open() {
  view.root.click()
  await vi.waitFor(() => expect(field("permission")).not.toBeNull())
}

beforeEach(() => {
  vi.resetAllMocks()
  document.body.replaceChildren()
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  HTMLDialogElement.prototype.close = function () {
    this.open = false
    this.dispatchEvent(new Event("close"))
  }
  rpc.mockImplementation(async (method: Method) => catalogs[method])
  draft = new Draft()
  draft.text = "keep draft"
  view = new NewChatOptions(changed)
  document.body.append(view.root)
  view.bind(draft, false)
})

it("按需读目录，隐藏内部预设，选择默认项不改变设置", async () => {
  expect(rpc).not.toHaveBeenCalled()
  await open()
  const presets = [...field("preset").options]
  expect(presets.map(p => p.value)).toEqual(["standard", "broken", "minimal"])
  expect(presets[1].disabled).toBe(true)
  expect(document.body.textContent).not.toContain("private failure")
  choose("preset", "minimal")
  expect(document.body.textContent).toContain("Tools")
  choose("preset", "standard")
  choose("permission", "read-only")
  expect(save().disabled).toBe(true)
  choose("permission", "")
  save().click()
  expect(draft.setup).toBeUndefined()
  expect(changed).toHaveBeenCalledExactlyOnceWith(draft)
  expect(rpc.mock.calls.map(([name]) => name)).toEqual(Object.keys(catalogs))
})

it("先确认主机权限说明，改选撤销勾选，切换模型清除旧推理强度", async () => {
  await open()
  choose("permission", "danger-full-access")
  expect(document.body.textContent).toContain("Review this choice")
  save().click()
  expect(changed).not.toHaveBeenCalled()
  confirm().click()
  expect(save().disabled).toBe(false)
  choose("permission", "review")
  expect(document.body.textContent).toContain("主机未提供权限说明")
  expect(confirm().checked).toBe(false)
  choose("permission", "read-only")
  expect(document.body.textContent).toContain("只查看文件")
  confirm().click()
  choose("preset", "minimal")
  choose("model", "1")
  choose("reasoningEffort", "high")
  choose("model", "0")
  expect(field("reasoningEffort").parentElement!.hidden).toBe(true)
  choose("model", "1")
  expect(field("reasoningEffort").value).toBe("")
  choose("reasoningEffort", "low")
  view.relabel()
  expect(confirm().checked).toBe(true)
  expect(field("reasoningEffort").value).toBe("low")
  save().click()
  expect(draft.setup).toEqual({
    preset: "minimal",
    permission: "read-only",
    provider: "second",
    model: "basic",
    reasoningEffort: "low",
  })
  expect(draft.text).toBe("keep draft")
  expect(changed).toHaveBeenCalledExactlyOnceWith(draft)
  await open()
  reset().click()
  expect(draft.setup).toBeUndefined()
  expect(changed).toHaveBeenCalledTimes(2)
})

it.each(["dsh-go-companion-full", "dsh-go-diagnostics", "removed"])(
  "默认预设 %s 不在可用列表时会明确提交首个可见预设",
  async id => {
    rpc.mockResolvedValueOnce({
      presets: [{ id: "ordinary" }, ...(id === "removed" ? [] : [{ id, isDefault: true }])],
    })
    await open()
    expect(field("preset").value).toBe("ordinary")
    save().click()
    expect(draft.setup).toEqual({ preset: "ordinary" })
  },
)

it("插件没有加载时跳过损坏的默认预设", async () => {
  rpc.mockResolvedValueOnce({
    presets: [{ id: "removed", broken: "missing plugin", isDefault: true }, { id: "ordinary" }],
  })
  await open()
  expect(field("preset").value).toBe("ordinary")
  save().click()
  expect(draft.setup).toEqual({ preset: "ordinary" })
})

it("已创建会话只能修正或放弃待应用项，不能重选预设", async () => {
  view.bind(draft, true)
  expect(view.root.hidden).toBe(true)
  draft.setup = { permission: "removed", provider: "second", model: "basic", reasoningEffort: "gone" }
  view.bind(draft, true)
  expect(view.root.hidden).toBe(false)
  await open()
  expect(rpc).not.toHaveBeenCalledWith("agentPresets/list")
  expect(field("preset")).toBeNull()
  expect(save().disabled).toBe(true)
  choose("permission", "read-only")
  confirm().click()
  expect(save().disabled).toBe(true)
  choose("reasoningEffort", "high")
  save().click()
  expect(draft.setup).toEqual({
    permission: "read-only",
    provider: "second",
    model: "basic",
    reasoningEffort: "high",
  })
  await open()
  reset().click()
  expect(draft.setup).toBeUndefined()
  expect(view.root.hidden).toBe(true)
  expect(draft.text).toBe("keep draft")
})

it("目录部分不可用时不静默删除待应用设置", async () => {
  draft.setup = { permission: "read-only", model: "basic", provider: "second" }
  view.bind(draft, true)
  rpc.mockRejectedValueOnce(new Error("private"))
  await open()
  expect(save().disabled).toBe(true)
  expect(document.body.textContent).not.toContain("private")
  document.querySelector<HTMLDialogElement>("dialog")!.close()
  expect(draft.setup?.permission).toBe("read-only")
  expect(changed).not.toHaveBeenCalled()
})

it("旧模型标识与目录序号碰巧相同时仍需用户明确重选", async () => {
  draft.setup = { provider: "missing", model: "0" }
  view.bind(draft, true)
  await open()
  expect(field("model").selectedOptions[0].text).toContain("不可用")
  expect(save().disabled).toBe(true)
  choose("model", "0")
  save().click()
  expect(draft.setup).toEqual({ provider: "first", model: "basic" })
})

it("目录读取失败不妨碍独立选择已加载的设置", async () => {
  rpc.mockRejectedValueOnce(new Error("private"))
  await open()
  expect(field("preset")).toBeNull()
  choose("model", "1")
  save().click()
  expect(draft.setup).toEqual({ provider: "second", model: "basic" })
})

it.each(["切走", "发送中", "设置已更新"])("%s 时拒绝旧弹窗保存或重置", async action => {
  await open()
  choose("preset", "minimal")
  const submit = save(),
    clear = reset()
  if (action === "切走") view.bind(new Draft(), false)
  if (action === "发送中") draft.sending = true
  if (action === "设置已更新") draft.setup = { permission: "read-only" }
  submit.click()
  clear.click()
  expect(changed).not.toHaveBeenCalled()
  expect(draft.setup?.preset).toBeUndefined()
})

it("切换时忽略旧目录回包，发送中不打开弹窗", async () => {
  let respond!: () => void
  rpc.mockImplementationOnce(
    () =>
      new Promise(resolve => {
        respond = () => resolve(catalogs["agentPresets/list"])
      }),
  )
  view.root.click()
  draft.sending = true
  view.bind(draft, true)
  respond()
  await vi.waitFor(() => expect(document.querySelector("dialog")).toBeNull())
  view.bind(draft, false)
  view.root.click()
  expect(rpc).toHaveBeenCalledTimes(3)
  expect(changed).not.toHaveBeenCalled()
})
