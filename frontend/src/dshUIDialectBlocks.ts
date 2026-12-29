// SPDX-FileCopyrightText: 2026 Fei2411 and the DS Bot contributors
// SPDX-License-Identifier: Apache-2.0
// Adapted from dsh_ui_dialect_genui.dart. See THIRD_PARTY_NOTICES.md.
import { tr } from "./i18n"
import { el } from "./ui"
import { text, type Data } from "./dshUIFields"
import { record } from "./dshUILive"
import { displayBlock } from "./dshUIDisplay"
import { styleLayout, styleText } from "./dshUIStyle"
import {
  dialectChart,
  diffData,
  inline,
  keyData,
  listData,
  rows,
  stepData,
  str,
  tableData,
} from "./dshUIDialectData"
function webKind(type: string) {
  switch (type) {
    case "button":
    case "input":
    case "select":
    case "checkbox":
    case "radio":
    case "switch":
    case "slider":
    case "textarea":
    case "submit":
    case "quiz":
      return tr("可交互内容")
    case "plot":
    case "echart":
    case "chart":
      return tr("图表")
    case "svg":
    case "diagram":
    case "mermaid":
    case "blocks":
      return tr("示意图")
    case "image":
    case "image-group":
      return tr("图片")
    case "audio":
      return tr("音频")
    case "video":
      return tr("视频")
    case "scene3d":
      return tr("3D 场景")
    case "file-tree":
      return tr("文件树")
    case "map":
      return tr("地图")
    default:
      return tr("这部分")
  }
}

export function web(type: string) {
  const badge = displayBlock({ type: "tag", tone: "muted", text: tr("{0} · 在网页版查看", webKind(type)) })
  badge.classList.add("dsh-ui-web")
  return badge
}

export function words(value: string, style?: Data, muted = false) {
  const body = el("div", "dsh-ui-rich")
  if (muted) body.classList.add("muted")
  const source = text(inline(value), 2000)
  let at = 0
  for (const m of source.matchAll(/\*\*([^*\n]+)\*\*|\x60([^\x60\n]+)\x60/g)) {
    body.append(source.slice(at, m.index), el(m[1] ? "strong" : "code", "", m[1] ?? m[2]))
    at = m.index + m[0].length
  }
  body.append(source.slice(at))
  return styleText(body, style)
}

function stat(raw: Data, hero = false) {
  const value = str(raw.value),
    label = str(raw.label) ?? (hero ? (str(raw.title) ?? "") : undefined)
  if (value == null || label == null) return
  const caption = str(raw.delta)
  const delta = caption?.trimStart()[0]
  const spark = rows(raw.spark)
  return displayBlock({
    type: "metric",
    value,
    label,
    caption,
    tone: delta === "+" ? "good" : delta === "-" || delta === "−" ? "bad" : undefined,
    style: hero || raw.size === "hero" ? { size: "display" } : undefined,
    trend: spark.every(Number.isFinite) ? spark.slice(-30) : undefined,
  })
}

export function accent(value: unknown) {
  switch (value) {
    case "success":
      return "green"
    case "warn":
    case "warning":
      return "amber"
    case "danger":
    case "error":
      return "red"
    case "info":
    case "accent":
      return "blue"
  }
}

export type Views = { steps: (raw: Data) => HTMLElement; table: (raw: Data) => HTMLElement }

export function dialectBlock(type: string, entry: Data, views: Views) {
  const title = str(entry.title)
  const label = str(entry.label)
  const list = rows(entry.items)
  const color = accent(entry.tone)
  const group = el("div", "dsh-ui-stack")
  switch (type) {
    case "text": {
      const content = str(entry.content ?? entry.text)
      if (!content) return
      const size = entry.size
      return words(
        content,
        {
          color,
          align: entry.align === "right" ? "end" : (entry.align ?? (entry.center === true ? "center" : undefined)),
          size:
            size === "display"
              ? "title"
              : size === "h1"
                ? "subtitle"
                : size === "caption"
                  ? size
                  : entry.mono === true
                    ? "mono"
                    : undefined,
          weight: size === "display" || size === "h1" || size === "h2" || size === "h3" ? "semibold" : undefined,
        },
        entry.tone === "muted" || size === "muted" || size === "caption",
      )
    }
    case "stat":
      return stat(entry)
    case "hero": {
      const number = stat(entry, true)
      if (number) group.append(number)
      if (title && (!number || label))
        group.append(words(title, { size: number ? undefined : "title", weight: "semibold" }))
      const subtitle = str(entry.subtitle)
      if (subtitle) group.append(words(subtitle, undefined, true))
      if (group.childElementCount) return styleLayout(group, { card: "tinted", background: color, gap: "S" })
      return
    }
    case "callout": {
      const content = str(entry.content ?? entry.text)
      if (title) group.append(words(title, { weight: "semibold", color: color ?? "blue" }))
      if (content) group.append(words(content))
      if (group.childElementCount) return styleLayout(group, { card: "tinted", background: color, gap: "S" })
      return
    }
    case "badge":
    case "avatar": {
      const value = type === "badge" ? label : str(entry.name)
      if (value) return displayBlock({ type: "badge", text: value, tone: entry.tone })
      return
    }
    case "progress":
      if (Number.isFinite(entry.value))
        return displayBlock({
          type,
          value: entry.value,
          label,
          caption: str(entry.valueLabel),
          shape: entry.variant,
        })
      return
    case "list":
    case "keyvalue":
    case "steps": {
      const items = type === "list" ? listData(entry) : type === "keyvalue" ? keyData(entry) : stepData(entry)
      if (!items.length) return
      return type === "steps"
        ? views.steps({ items })
        : displayBlock({ type: type === "list" ? "list" : "keyValue", items })
    }
    case "table": {
      const data = tableData(entry)
      return data && views.table(data)
    }
    case "chart":
      return dialectChart(entry) ?? web(type)
    case "timeline": {
      const timeline = el("ol", "dsh-ui-timeline")
      for (const event of list.filter(record).slice(0, 24)) {
        const name = str(event.title),
          time = str(event.time),
          desc = str(event.desc)
        if (!name) continue
        const li = el("li")
        li.append(words(time ? time + " · " + name : name, { weight: "medium" }))
        if (desc) li.append(words(desc, { size: "caption" }, true))
        timeline.append(li)
      }
      if (timeline.childElementCount) return timeline
      return
    }
    case "json":
    case "copy":
    case "code":
    case "diff": {
      const code =
        type === "json"
          ? JSON.stringify(entry.value ?? null, null, 2)
          : type === "diff"
            ? diffData(entry)
            : type === "code"
              ? entry.code
              : entry.text
      if (typeof code !== "string" || !code) return
      const language = type === "json" || type === "diff" ? type : str(entry.lang)
      if (type === "copy" && label) group.append(words(label, { size: "caption" }, true))
      group.append(displayBlock({ type: "codeBlock", language, code }))
      return group
    }
    case "link": {
      const name = label ?? str(entry.href)
      return name ? words(name) : undefined
    }
    case "breadcrumb": {
      const path = list.map(str).filter(Boolean).join(" › ")
      return path ? words(path, { size: "caption" }, true) : undefined
    }
    case "divider":
      group.append(displayBlock({ type }))
      if (label) group.append(words(label, { size: "caption", weight: "medium", align: "center" }, true))
      return group
    case "spacer":
      return displayBlock({ type })
    case "arrow":
    case "icon":
      return
    default:
      return web(type)
  }
}
