import { chatPreference } from "./chatPreference"
import {
  Bug,
  ClipboardCheck,
  CodeXml,
  FolderOpen,
  GitCompare,
  Lightbulb,
  MessageSquareText,
  Terminal,
  TextCursorInput,
  type IconNode,
} from "lucide"
import { tr } from "./i18n"
import { button, el, notify } from "./ui"
import "./chatSuggestions.css"

const preference = "dsh-go.chat-suggestions"

function enabled() {
  return localStorage.getItem(preference) !== "false"
}

export function chatSuggestionsSwitch(dialog: HTMLDialogElement) {
  return chatPreference(
    dialog,
    preference,
    button(tr("聊天建议"), MessageSquareText, "chat-suggestions-switch"),
    tr("显示起始页的聊天建议"),
    tr("无法确认聊天建议设置已保存，请重试。"),
    on => {
      for (const list of document.querySelectorAll<HTMLElement>(".chat-suggestions")) {
        list.hidden = !on
        list.dispatchEvent(new Event("change"))
      }
    },
  )
}

type ChatKind = "dsh" | "agent"
type Suggestion = [icon: IconNode, title: string, detail: string, prompt: string]

function suggestions(kind: ChatKind): Suggestion[] {
  if (kind === "agent") {
    return [
      [
        FolderOpen,
        tr("讲讲这个项目"),
        tr("结构、入口和运行"),
        tr("读一下当前目录里的项目，讲讲它是做什么的、代码怎么组织、入口在哪，以及怎么在本地跑起来。"),
      ],
      [
        Bug,
        tr("找个 bug 修掉"),
        tr("复现、修好再验证"),
        tr("在这个项目里找一个真实存在的 bug：先说明怎么复现，再修好它，最后跑相关的测试或检查，确认已经修好。"),
      ],
      [
        ClipboardCheck,
        tr("补几个测试"),
        tr("挑最缺测试的地方"),
        tr("找出这个项目里最重要、又最缺测试的一处逻辑，给它补上测试并跑通。"),
      ],
      [
        GitCompare,
        tr("看看最近的改动"),
        tr("提交和本地修改"),
        tr("看看这个仓库最近的提交和还没提交的改动，概括一下在做什么，指出明显的问题。"),
      ],
    ]
  }
  return [
    [FolderOpen, tr("看看工作区"), tr("列出文件和项目"), tr("看看工作区里现在有哪些文件和项目，简单介绍一下。")],
    [
      CodeXml,
      tr("写个小脚本"),
      tr("统计词频并跑一次"),
      tr("写一个 Python 脚本：统计一个文本文件里出现最多的 20 个词，并运行一次给我看结果。"),
    ],
    [
      Terminal,
      tr("新建项目"),
      tr("Node.js 带测试"),
      tr("在工作区新建一个 Node.js 项目，配好 TypeScript 和一个最小的单元测试。"),
    ],
    [
      Lightbulb,
      tr("讲讲 Git"),
      tr("rebase 和 merge"),
      tr("用一个具体例子解释 git rebase 和 git merge 的区别，各自什么时候用。"),
    ],
  ]
}

export type ChatStarter = { title: string; subtitle?: string; text: string }

export function chatSuggestions(
  kind: ChatKind,
  insert: (prompt: string) => boolean | void,
  starters?: readonly ChatStarter[],
) {
  const cards = el("fieldset", "chat-suggestions")
  cards.hidden = !enabled()
  if (starters) cards.append(el("legend", "", tr("主机快捷文本")))
  else cards.setAttribute("aria-label", tr("聊天建议"))
  const choices = starters
    ? starters.map<Suggestion>(({ title, subtitle, text }) => [TextCursorInput, title, subtitle ?? "", text])
    : suggestions(kind)
  for (const [icon, title, detail, prompt] of choices) {
    const pick = button("", icon)
    pick.title = starters ? tr("将“{0}”插入草稿，不会发送", title) : prompt
    const name = starters ? pick.title : title
    pick.setAttribute("aria-label", detail ? name + " · " + detail : name)
    const label = el("span")
    label.append(el("strong", "", title))
    if (detail) label.append(el("small", "", detail))
    pick.append(label)
    pick.onclick = () => {
      if (!cards.isConnected || cards.hidden || cards.disabled || document.hidden) return
      if (insert(prompt) === false)
        notify(starters ? tr("输入框正忙或正在编辑命令，无法插入快捷文本。") : tr("草稿正在发送，请稍后重试。"))
    }
    cards.append(pick)
  }
  return cards
}
