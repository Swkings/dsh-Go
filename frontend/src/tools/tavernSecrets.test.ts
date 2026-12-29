// @vitest-environment jsdom
import { expect, it } from "vitest"
import { showSecrets } from "./tavernSecrets"

it("单独核对声明和历史，拒绝展示未核实的计数或原始内容", () => {
  const panel = document.createElement("section")
  const view = {
    declared: true,
    valid: true,
    slots: 2,
    history: true,
    historyValid: false,
    bindings: 19,
    issues: ["private"],
    id: "private",
    value: "private",
    template: "private",
  }
  showSecrets(panel, view)
  expect(panel.textContent).toContain("当前声明 · 2 个槽位")
  expect(panel.textContent).toContain("无法核实当前分支的历史绑定")
  expect(panel.innerHTML).not.toMatch(/19|private/)
  showSecrets(panel, { ...view, valid: false, historyValid: true })
  expect(panel.textContent).toContain("无法核实当前声明")
  expect(panel.textContent).toContain("当前分支 · 19 条历史绑定")
  expect(panel.textContent).not.toContain("2 个槽位")
  expect(panel.querySelector("button")).toBeNull()
})

it("区分空记录、旧保护标记和没有声明的会话，换分支时清空", () => {
  const panel = document.createElement("section")
  showSecrets(panel, { history: true, historyValid: true, bindings: 0 })
  expect(panel.textContent).toContain("0 条历史绑定")
  expect(panel.textContent).not.toContain("声明")
  for (const bindings of ["private", -1, 0.5, undefined]) {
    showSecrets(panel, { history: true, historyValid: true, bindings })
    expect(panel.textContent).toContain("无法核实")
    expect(panel.textContent).not.toContain("private")
  }
  showSecrets(panel, null)
  expect(panel.childElementCount).toBe(0)
})
