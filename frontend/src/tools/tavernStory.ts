import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { el } from "../ui"

export function packStoryNotice() {
  return el(
    "p",
    "muted",
    tr(
      "开启自动导演后，完整回复可推进玩法包剧情。剧情条件使用本轮结算后的状态。关闭自动更新时使用已存值。手动或自动规划都可能向导演模型发送章节进度。",
    ),
  )
}

type Row = Record<string, unknown>

function record(value: unknown): value is Row {
  return typeof value === "object" && value !== null && !Array.isArray(value)
}

function rows(value: unknown): Row[] {
  return Array.isArray(value) ? value.filter(record) : []
}

function label(value: unknown) {
  return typeof value === "string" ? maskSecrets(value.trim()) : ""
}

function count(value: unknown): value is number {
  return typeof value === "number" && Number.isSafeInteger(value) && value >= 0
}

// Diagnostics can include expressions, private state and arbitrary card annotations.
function issueText({ code, path, kind }: Row) {
  if (code === "story_annotation" || kind === "unknown") return ""
  if (code === "story_condition") {
    const match = typeof path === "string" && /^\/(acts|endings)\/(\d+)\/when$/.exec(path)
    if (match && count(Number(match[2]))) {
      const number = Number(match[2]) + 1
      return match[1] === "acts"
        ? tr("第 {0} 章的推进条件无效。", number)
        : tr("第 {0} 个结局的解锁条件无效。", number)
    }
    return tr("剧情条件无效。")
  }
  if (typeof code === "string" && code.startsWith("story_runtime_"))
    return tr("已保存的剧情进度与当前设定不兼容。")
  if (
    code === "story_state" ||
    code === "story_state_definition_unavailable" ||
    code === "story_gameplay_state_unavailable"
  )
    return tr("无法读取剧情条件所需的状态。")
  return tr("请检查角色卡中的剧情设定。")
}

export function showStory(panel: HTMLElement, story: unknown) {
  panel.replaceChildren()
  if (!record(story) || story.defined === false) return
  const heading = el("strong", "", tr("剧情进度"))
  panel.append(heading)
  if (story.valid === true && story.executable !== false && story.unresolved !== true) {
    const historical = story.historical === true
    const status = historical ? [tr("旧版存档")] : []
    if (story.completed === true) status.push(tr("已完成"))
    else if (!historical) status.push(story.automaticEnabled === true ? tr("自动推进") : tr("自动推进已关闭"))
    heading.append(el("small", "muted", status.join(" · ")))
    if (historical)
      panel.append(el("p", "muted", tr("只有当前剧情与存档一致，且已开启自动导演，才能在完整回复后继续。")))
    const act = record(story.currentAct) ? story.currentAct : {}
    const title = label(act.title) || label(story.currentActId) || label(act.id)
    if (title) {
      const chapter = count(story.currentActIndex)
        ? tr("第 {0} 章 · {1}", story.currentActIndex + 1, title)
        : title
      panel.append(el("b", "", chapter))
    }
    const goal = label(act.goal)
    if (goal) panel.append(el("p", "", tr("目标") + " · " + goal))
    if (count(story.actTurns)) {
      const change = rows(story.changes).find(
        c => c.path === "/actTurns" && c.new === story.actTurns && c.oldExists === true,
      )
      const turns = [
        tr("本章轮数 · {0}", count(change?.old) ? change.old + " → " + story.actTurns : story.actTurns),
      ]
      if (count(act.minTurns) && act.minTurns > 0) turns.push(tr("至少 {0} 轮", act.minTurns))
      if (count(act.maxTurns)) turns.push(tr("最多 {0} 轮", act.maxTurns))
      panel.append(el("small", "muted", turns.join(" · ")))
    }

    const titles = new Map<string, string>()
    for (const effect of rows(story.effects)) {
      if (effect.source !== "story") continue
      if (effect.type === "unlock" && effect.kind === "ending") titles.set(label(effect.id), label(effect.title))
      if (effect.type === "advance" && (effect.reason === "condition" || effect.reason === "maximum")) {
        panel.append(
          el(
            "small",
            "muted",
            effect.reason === "maximum" ? tr("本轮达到章节轮数上限。") : tr("本轮满足了章节推进条件。"),
          ),
        )
      }
    }
    const endings = Array.isArray(story.unlockedEndings) ? story.unlockedEndings.map(label).filter(Boolean) : []
    if (endings.length) {
      const list = el("ul")
      for (const id of endings) list.append(el("li", "", titles.get(id) || id))
      panel.append(el("b", "", tr("已解锁结局")), list)
    }
  } else panel.append(el("p", "problem", tr("剧情进度不可用。")))
  for (const issue of new Set(rows(story.issues).map(issueText))) {
    if (issue) panel.append(el("p", "problem", issue))
  }
}
