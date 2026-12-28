import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { el } from "../ui"

// The planner can echo a selector in prose, including in an older plan.
export function directorText(text: string) {
  return maskSecrets(text).replace(/dshgo\.pack\.event:[a-f0-9]{64}(?::\d+)?/gi, () => tr("玩法包事件"))
}

function literals(panel: HTMLElement, heading: string, values: unknown) {
  if (!Array.isArray(values)) return
  const list = el("ul")
  for (const text of values) {
    if (typeof text === "string" && text.trim()) list.append(el("li", "", directorText(text)))
  }
  if (list.childElementCount) panel.append(el("b", "", heading), list)
}

// Only the branch summary is public. The director output contains raw proposals.
export function showEvents(panel: HTMLElement, snapshot: unknown, enabled: boolean) {
  panel.replaceChildren()
  if (!snapshot || typeof snapshot !== "object" || Array.isArray(snapshot)) return
  const events = snapshot as Record<string, unknown>
  const pack = events.pack === true
  const issues = Array.isArray(events.issues) ? events.issues : []
  const codes = issues.filter(
    code => typeof code === "string" && (code === "state-protected" || /^[a-z][a-z0-9_]*$/.test(code)),
  )
  const restricted = codes.includes("state-protected") || codes.includes("director_protected")
  const valid = events.valid === true && !restricted
  const needsConsent =
    pack && events.executable === false && issues.length === 1 && issues[0] === "director_pack_prompts_disabled"
  const status = !valid || (pack && !events.executable && codes.length > 0)
    ? needsConsent ? tr("提示未授权") : tr("无效或受保护")
    : !enabled
      ? tr("自动导演已关闭")
      : events.executable === true
        ? tr("可执行")
        : tr("未配置事件规则")
  const heading = el("strong", "", pack ? tr("玩法包事件 · 当前分支") : tr("角色卡事件 · 当前分支"))
  heading.append(el("small", valid ? "muted" : "problem", status))
  panel.append(
    heading,
    el(
      "p",
      "muted",
      pack
        ? tr(
            "规划时，导演模型可能收到事件名称。开启自动导演后，通过规则检查的玩法包事件可触发本地通知或解锁内容。",
          )
        : tr("开启自动导演后，酒馆按角色卡规则处理事件，提示可能发送给主模型。关闭期间不执行事件规则。"),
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
  if (!restricted && counts.childElementCount) panel.append(counts)
  if (valid) {
    literals(panel, tr("当前消息的本地通知"), events.notices)
    literals(panel, tr("当前消息的解锁项"), events.unlocks)
  }
  const text = maskSecrets([...new Set(codes)].join(" · "))
  if (text) panel.append(el("p", "problem", tr("问题码 · {0}", text)))
}
