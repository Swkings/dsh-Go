import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { el } from "../ui"

function literals(panel: HTMLElement, heading: string, values: unknown) {
  if (!Array.isArray(values)) return
  const list = el("ul")
  for (const text of values) {
    if (typeof text === "string" && text.trim()) list.append(el("li", "", maskSecrets(text)))
  }
  if (list.childElementCount) panel.append(el("b", "", heading), list)
}

// Only the branch summary is public. The director output contains raw proposals.
export function showEvents(panel: HTMLElement, snapshot: unknown, enabled: boolean) {
  panel.replaceChildren()
  if (!snapshot || typeof snapshot !== "object" || Array.isArray(snapshot)) return
  const events = snapshot as Record<string, unknown>
  const valid = events.valid === true
  const status = !valid
    ? tr("无效或受保护")
    : !enabled
      ? tr("自动导演已关闭")
      : events.executable === true
        ? tr("可执行")
        : tr("未配置事件规则")
  const heading = el("strong", "", tr("角色卡事件 · 当前分支"))
  heading.append(el("small", valid ? "muted" : "problem", status))
  panel.append(
    heading,
    el(
      "p",
      "muted",
      tr("开启自动导演后，酒馆按角色卡规则处理事件，提示可能发送给主模型。关闭期间不执行事件规则。"),
    ),
  )

  const counts = el("dl")
  const metrics: [string, unknown][] = [
    [tr("有效处理器"), events.handlers],
    [tr("已消费的事件与处理器配对"), events.consumed],
    [tr("已触发的一次性规则"), events.fired],
    [tr("待发送提示"), events.pending],
  ]
  for (const [name, value] of metrics) {
    if (typeof value !== "number" || !Number.isSafeInteger(value) || value < 0) continue
    const group = el("div")
    group.append(el("dt", "muted", name), el("dd", "", String(value)))
    counts.append(group)
  }
  if (counts.childElementCount) panel.append(counts)
  if (valid) {
    literals(panel, tr("当前消息的本地通知"), events.notices)
    literals(panel, tr("当前消息的解锁项"), events.unlocks)
  }
  if (Array.isArray(events.issues)) {
    const codes = events.issues.filter(code => typeof code === "string" && /^[a-z][a-z0-9_]*$/.test(code))
    const text = maskSecrets([...new Set(codes)].join(" · "))
    if (text) panel.append(el("p", "problem", tr("问题码 · {0}", text)))
  }
}
