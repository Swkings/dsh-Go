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
export function showEvents(panel: HTMLElement, snapshot: unknown, enabled: boolean, stateAvailable: boolean) {
  panel.replaceChildren()
  if (!snapshot || typeof snapshot !== "object" || Array.isArray(snapshot)) return
  const events = snapshot as Record<string, unknown>
  const pack = events.pack === true
  const combined = pack && events.card === true
  const issues = Array.isArray(events.issues) ? events.issues : []
  const codes = issues.filter(
    code => typeof code === "string" && (code === "state-protected" || /^[a-z][a-z0-9_]*$/.test(code)),
  )
  const restricted = codes.includes("state-protected") || codes.includes("director_protected")
  const valid = events.valid === true && !restricted
  // A valid historical result can coexist with a grant missing on the current branch.
  const onlyIssue = pack && issues.length === 1 ? issues[0] : undefined
  const promptBlocked = onlyIssue === "director_pack_prompts_disabled"
  const stateBlocked = onlyIssue === "director_pack_state_disabled"
  let status: string
  if (events.executable === false && promptBlocked) status = tr("提示未授权")
  else if (events.executable === false && stateBlocked)
    status = stateAvailable ? tr("状态事件未授权") : tr("自动更新已关闭")
  else if (!valid || (pack && !events.executable && codes.length)) status = tr("无效或受保护")
  else if (!enabled) status = tr("自动导演已关闭")
  else if (combined && events.executable === true && (promptBlocked || stateBlocked)) status = tr("部分可执行")
  else status = events.executable === true ? tr("可执行") : tr("未配置事件规则")
  const title = combined
    ? tr("角色卡与玩法包事件 · 当前分支")
    : pack
      ? tr("玩法包事件 · 当前分支")
      : tr("角色卡事件 · 当前分支")
  const heading = el("strong", "", title)
  heading.append(el("small", valid ? "muted" : "problem", status))
  const summary = combined
    ? tr(
        "计数为双方合计，通知与解锁合并显示。规划时，导演模型可能收到事件名称。开启自动导演后，角色卡提示可能发送给主模型。修改状态的角色卡规则还需开启自动更新。",
      )
    : pack
      ? tr("规划时，导演模型可能收到事件名称。开启自动导演后，通过规则检查的玩法包事件可触发本地通知或解锁内容。")
      : tr("开启自动导演后，酒馆按角色卡规则处理事件，提示可能发送给主模型。关闭期间不执行事件规则。")
  panel.append(heading, el("p", "muted", summary))

  let hint = ""
  if (combined && stateBlocked)
    hint = stateAvailable
      ? tr("玩法包事件尚未获得状态授权。")
      : tr("请在「状态」中开启自动更新。关闭期间，玩法包事件及其提示投递暂停。")
  else if (stateBlocked && events.executable === false && !stateAvailable)
    hint = tr("请在「状态」中开启自动更新，再回到这里核对授权。关闭期间，玩法包事件和提示投递暂停。")
  else if (promptBlocked)
    hint = combined
      ? tr("含提示的玩法包规则需要单独授权。授权前整条规则暂停，角色卡提示不受影响。")
      : tr("含提示的事件规则需要单独授权。授权前，整条规则都不会执行。")
  if (hint) panel.append(el("p", "", hint))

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
