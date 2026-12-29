// @vitest-environment jsdom
import { afterEach, expect, it } from "vitest"
import type { TodoItem } from "./api"
import { applyLanguage } from "./i18n"
import { TodoDock } from "./todos"

const read: TodoItem = { content: "读代码", status: "completed" }
const fix: TodoItem = { content: "给提交加锁", status: "in_progress" }
const test: TodoItem = { content: "跑测试", status: "pending" }
const docs: TodoItem = { content: "更新 README", status: "pending" }

afterEach(async () => {
  await applyLanguage("zh")
  document.body.replaceChildren()
})

it("counts completed items, prioritizes the active item, then shows the next pending item", () => {
  const dock = new TodoDock()
  const { root } = dock
  document.body.append(root)
  expect(root.hidden).toBe(true)
  dock.update([read, test, fix, docs], true)
  const header = root.querySelector("summary")!
  expect(header.textContent).toBe("1/4正在：给提交加锁")
  expect(header.querySelector("progress")!.position).toBe(0.25)
  header.click()
  expect(root.open).toBe(true)
  expect([...root.querySelectorAll("li")].map(item => item.textContent)).toEqual([
    "读代码",
    "跑测试",
    "给提交加锁",
    "更新 README",
  ])
  expect(root.querySelector("[aria-current]")?.textContent).toBe("给提交加锁")
  dock.update([read, fix, test], false)
  expect(header.textContent).toBe("1/3下一步：给提交加锁")
  expect(root.open).toBe(true)
  const fixed: TodoItem = { ...fix, status: "completed" }
  dock.update([read, fixed, test], true)
  expect(header.textContent).toBe("2/3下一步：跑测试")
  for (const running of [true, false]) {
    dock.update([read, fixed], running)
    expect(header.textContent).toBe("2/2全部完成")
    expect(header.querySelector("progress")!.position).toBe(1)
  }
  header.click()
  expect(root.open).toBe(false)
  dock.update([], true)
  expect(root.hidden).toBe(true)
  expect(root.textContent).toBe("")
})

it("relabels the open checklist without interpreting host markup or showing credential assignments", async () => {
  const dock = new TodoDock()
  dock.update([{ ...fix, content: "<img> token=example" }], true)
  dock.root.open = true
  await applyLanguage("en")
  dock.relabel()
  expect(dock.root.open).toBe(true)
  expect(dock.root.querySelector("summary")?.textContent).toContain("Working on <img>")
  expect(dock.root.querySelector("img")).toBeNull()
  expect(dock.root.outerHTML).not.toContain("example")
})

it("keeps the latest host tasks while the dock is hidden and never reveals an empty dock", () => {
  const dock = new TodoDock()
  dock.update([fix], true)
  dock.root.open = true
  dock.setHidden(true)
  dock.update([read, test])
  dock.relabel()
  expect(dock.root.hidden).toBe(true)
  expect(dock.root.open).toBe(false)
  expect(dock.root.textContent).toBe("")
  dock.setHidden(false)
  expect(dock.root.hidden).toBe(false)
  expect(dock.root.querySelector("summary")?.textContent).toBe("1/2下一步：跑测试")
  dock.setHidden(true)
  dock.update([])
  dock.setHidden(false)
  expect(dock.root.hidden).toBe(true)
})
