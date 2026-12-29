// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { applyLanguage } from "../i18n"
import { showState } from "./tavernState"

const service = vi.hoisted(() => ({ TavernState: vi.fn(), TavernAgentRuns: vi.fn() }))
vi.mock("../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => service)
vi.mock("../api", () => ({ api: {} }))

const saved = vi.fn()
const dialog = document.createElement("dialog")
const tick = () => vi.advanceTimersByTimeAsync(0)
const open = () => dialog.querySelector<HTMLButtonElement>(".tavern-runs-open")!.click()
const back = () => dialog.querySelector<HTMLButtonElement>(".tavern-runs-back")!.click()
const entries = () => [...dialog.querySelectorAll(".tavern-runs-list li")]
const run = {
  kind: "state.user",
  at: 1_700_000_000_000,
  node: 1,
  current: true,
  committed: true,
  changes: 0,
  issues: 0,
  effects: 0,
  accepted: 0,
  rejected: 0,
}

beforeEach(async () => {
  vi.resetAllMocks()
  vi.useFakeTimers()
  dialog.replaceChildren()
  document.body.replaceChildren(dialog)
  dialog.showModal = () => {
    dialog.open = true
  }
  dialog.close = () => {
    dialog.open = false
    dialog.dispatchEvent(new Event("close"))
  }
  service.TavernState.mockResolvedValue({ legacy: true, valueExists: true, values: { score: 5 } })
  showState(dialog, "card", "room", saved)
  await tick()
})

afterEach(() => {
  if (dialog.open) dialog.close()
  vi.useRealTimers()
})

it("loads only on demand, keeps service order and shows branch and commit status without raw fields", async () => {
  const search = dialog.querySelector<HTMLInputElement>("input[type=search]")!
  search.value = "score"
  search.dispatchEvent(new Event("input"))
  expect(service.TavernAgentRuns).not.toHaveBeenCalled()
  service.TavernAgentRuns.mockResolvedValueOnce([
    { ...run, changes: 3, effects: 2, accepted: 1, result: { value: "private" } },
    { ...run, kind: "state.tool_batch", current: false, committed: false, issues: 4, rejected: 5 },
    { ...run, kind: "director.secret_failure", current: false, node: 0, at: run.at - 1000 },
    { ...run, kind: "unknown-private", path: "/private", value: "<b>private</b>" },
  ])
  open()
  expect(dialog.textContent).toContain("正在加载")
  await tick()
  expect(service.TavernAgentRuns).toHaveBeenCalledExactlyOnceWith("card", "room")
  expect(dialog.textContent).toContain("所有分支最近 100 条")
  const rows = entries()
  expect(rows.map(item => item.querySelector("strong")!.textContent)).toEqual(["你改的", "模型改的", "导演没成", "其他"])
  expect(rows[0].textContent).toContain("当前分支 · 变更 3 项 · 效果 2 项 · 接受 1 项")
  expect(rows[0].querySelector("time")!.textContent).toBe(
    new Date(run.at).toLocaleString("zh", { dateStyle: "short", timeStyle: "medium" }),
  )
  expect(rows[0].querySelector("time")!.dateTime).toBe(new Date(run.at).toISOString())
  expect(rows[1].textContent).toContain("其他分支 · 未提交 · 问题 4 项 · 拒绝 5 项")
  expect(rows[2].textContent).toContain("未关联消息或消息已删除")
  expect(rows[2].textContent).not.toContain("其他分支")
  expect(dialog.innerHTML).not.toMatch(/private|score/)
  expect(dialog.querySelector("li button, li a, pre, textarea")).toBeNull()
  back()
  expect(dialog.querySelector("input[type=search]")).toBe(search)
  expect(search.value).toBe("score")
  expect(service.TavernState).toHaveBeenCalledOnce()
  expect(saved).not.toHaveBeenCalled()
})

it("represents all run families and displays the full 100-entry window", async () => {
  const kinds = [
    "state.tool", "state.rules", "state.terminal", "director.success", "director.tick",
    "director.failure", "director.event", "director.event_apply", "story.rules",
    "director.secret_proposal", "director.secret_bind", "other",
  ]
  service.TavernAgentRuns.mockResolvedValueOnce(
    Array.from({ length: 100 }, (_, i) => ({ ...run, at: run.at - i, kind: kinds[i] ?? "state.user" })),
  )
  open()
  await tick()
  expect(entries()).toHaveLength(100)
  expect(entries().slice(0, kinds.length).map(item => item.querySelector("strong")!.textContent)).toEqual([
    "模型改的", "卡的规则", "回合中断", "导演", "导演", "导演没成", "卡事件", "卡事件", "剧情", "秘密", "秘密", "其他",
  ])
})

it("translates run labels when reopening after a language change", async () => {
  try {
    await applyLanguage("en")
    service.TavernAgentRuns.mockResolvedValueOnce([{ ...run, kind: "director.event", current: false }])
    open()
    await tick()
    expect(entries()[0].textContent).toContain("Card event")
    expect(entries()[0].textContent).toContain("Another branch")
  } finally {
    await applyLanguage("zh")
  }
})

it("omits out-of-range timestamps without losing the record or surrounding rows", async () => {
  service.TavernAgentRuns.mockResolvedValueOnce([
    { ...run, at: Number.MAX_SAFE_INTEGER },
    run,
    { ...run, at: Number.MIN_SAFE_INTEGER },
  ])
  open()
  await tick()
  expect(entries().map(item => !!item.querySelector("time"))).toEqual([false, true, false])
  expect(dialog.textContent).not.toContain("Invalid Date")
})

it("offers a safe retry and distinguishes unavailable from empty history", async () => {
  service.TavernAgentRuns.mockRejectedValueOnce(new Error("private diagnostic")).mockResolvedValueOnce([])
  open()
  await tick()
  expect(dialog.textContent).toContain("无法读取后台记录")
  expect(dialog.textContent).not.toContain("private")
  dialog.querySelector<HTMLButtonElement>('[role="status"] + button')!.click()
  await tick()
  expect(service.TavernAgentRuns).toHaveBeenCalledTimes(2)
  expect(dialog.textContent).toContain("还没有记录")
  expect(dialog.textContent).not.toContain("重试")
  expect(entries()).toHaveLength(0)
})

it.each(["back", "close"])("cancels an unfinished read on %s and ignores its late result", async exit => {
  let resolve!: (entries: unknown[]) => void
  const pending = Object.assign(new Promise(done => (resolve = done)), { cancel: vi.fn() })
  service.TavernAgentRuns.mockReturnValueOnce(pending).mockResolvedValueOnce([])
  open()
  if (exit === "back") {
    back()
    open()
  } else dialog.close()
  expect(pending.cancel).toHaveBeenCalledOnce()
  resolve([run])
  await tick()
  expect(dialog.querySelector("li")).toBeNull()
  if (exit === "back") expect(dialog.textContent).toContain("还没有记录")
  expect(saved).not.toHaveBeenCalled()
})

it("expands ordered state receipts locally and keeps acceptance distinct from a committed turn", async () => {
  const audit = {
    codes: ["terminal-not-normal", "private-unknown"],
    receipts: [
      { actor: "model", op: "add", accepted: true, changed: true, conflict: true, clamps: 1, path: "/private", value: "private" },
      { actor: "model", op: "set", accepted: false, changed: false, codes: ["unknown_path"], why: "private" },
      { actor: "private-actor", op: "private-op", status: "private-status", accepted: false, changed: false, codes: ["private-code"] },
    ],
  }
  service.TavernAgentRuns.mockResolvedValueOnce([
    { ...run, kind: "state.tool", committed: false, audit },
    { ...run, kind: "state.terminal", audit: { codes: ["duplicate_id"] } },
    { ...run, node: 0, audit },
    { ...run, kind: "director.secret_bind", audit },
    run,
  ])
  open()
  await tick()
  const details = [...dialog.querySelectorAll<HTMLDetailsElement>(".tavern-run-audit")]
  expect(details).toHaveLength(2)
  expect(details[0].textContent).toBe("操作收据")
  details[0].open = true
  await tick()
  expect(details[0].textContent).toContain("已接受的操作也未保存")
  expect(details[0].textContent).toContain("回复未正常结束")
  const items = [...details[0].querySelectorAll("li")]
  expect(items).toHaveLength(3)
  expect(items[0].textContent).toContain("模型 · 调整数值 · 已接受，有变更 · 原值与预期不符 · 按限制调整 1 处")
  expect(items[1].textContent).toContain("已拒绝")
  expect(items[1].textContent).toContain("找不到有效的状态路径")
  details[0].open = false
  details[1].open = true
  await tick()
  expect(details[1].textContent).toContain("工具调用标识重复")
  details[0].open = true
  await tick()
  expect(details[0].querySelectorAll("li")).toHaveLength(3)
  expect(dialog.innerHTML).not.toContain("private")
  expect(service.TavernAgentRuns).toHaveBeenCalledOnce()
  expect(saved).not.toHaveBeenCalled()
})

it.each([
  ["zh", "操作收据", "条件满足"], ["en", "Operation receipts", "Condition met"],
  ["es", "Comprobantes de operaciones", "Condición cumplida"], ["ja", "操作の実行記録", "条件を満たす"],
  ["ko", "작업 결과 기록", "조건 충족"], ["ru", "Результаты операций", "Условие выполнено"],
] as const)("localizes rule receipts in %s", async (language, title, match) => {
  try {
    await applyLanguage(language)
    const rule = { actor: "rules", op: "rule", accepted: true, changed: false }
    service.TavernAgentRuns.mockResolvedValueOnce([{
      ...run, kind: "state.rules", audit: {
        receipts: [
          { ...rule, status: "matched", actionAccepted: true, consumedOnce: true },
          { ...rule, status: "matched", actionAccepted: false },
          { ...rule, status: "once_skipped" },
          { ...rule, op: "other", accepted: false, skipped: 8 },
        ],
      },
    }])
    open()
    await tick()
    const details = dialog.querySelector<HTMLDetailsElement>(".tavern-run-audit")!
    expect(details.textContent).toBe(title)
    details.open = true
    await tick()
    expect(details.textContent).toContain(match)
    expect(details.textContent).toContain("8")
    if (language === "zh") {
      expect(details.textContent).toContain("条件满足 · 有动作被接受 · 已计入一次性触发")
      expect(details.textContent).toContain("条件满足 · 没有动作被接受")
      expect(details.textContent).toContain("已触发过，本次跳过")
    }
  } finally {
    await applyLanguage("zh")
  }
})
