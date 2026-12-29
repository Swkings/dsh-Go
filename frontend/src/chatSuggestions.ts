import {
  Bug,
  ClipboardCheck,
  CodeXml,
  FolderOpen,
  GitCompare,
  Lightbulb,
  MessageSquareText,
  Terminal,
  type IconNode,
} from "lucide"
import { tr } from "./i18n"
import { button, el, notify } from "./ui"
import "./chatSuggestions.css"

const preference = "dsh-go.chat-suggestions"

function enabled() {
  return localStorage.getItem(preference) !== "false"
}

function save(on: boolean) {
  try {
    localStorage.setItem(preference, String(on))
    return localStorage.getItem(preference) === String(on)
  } catch {
    return false
  }
}

export function chatSuggestionsSwitch(dialog: HTMLDialogElement) {
  const toggle = button(tr("聊天建议"), MessageSquareText, "chat-suggestions-switch")
  toggle.setAttribute("role", "switch")
  toggle.title = tr("显示起始页的聊天建议")
  const state = el("small", "muted")
  state.setAttribute("aria-hidden", "true")
  toggle.append(state)
  const error = el("p", "problem")
  error.setAttribute("role", "alert")
  function reflect(on: boolean) {
    toggle.setAttribute("aria-checked", String(on))
    state.textContent = on ? tr("已开启") : tr("已停用")
  }
  reflect(enabled())
  toggle.onclick = () => {
    const on = toggle.getAttribute("aria-checked") !== "true"
    if (!save(on)) {
      error.textContent = tr("无法确认聊天建议设置已保存，请重试。")
      dialog.append(error)
      return
    }
    error.remove()
    reflect(on)
    for (const list of document.querySelectorAll<HTMLElement>(".chat-suggestions")) list.hidden = !on
  }
  return toggle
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

export function chatSuggestions(kind: ChatKind, insert: (prompt: string) => boolean | void) {
  const cards = el("fieldset", "chat-suggestions")
  cards.hidden = !enabled()
  cards.setAttribute("aria-label", tr("聊天建议"))
  for (const [icon, title, detail, prompt] of suggestions(kind)) {
    const pick = button("", icon)
    pick.title = prompt
    pick.setAttribute("aria-label", title + " · " + detail)
    const label = el("span")
    label.append(el("strong", "", title), el("small", "", detail))
    pick.append(label)
    pick.onclick = () => {
      if (!cards.isConnected || cards.hidden || cards.disabled) return
      if (insert(prompt) === false) notify(tr("草稿正在发送，请稍后重试。"))
    }
    cards.append(pick)
  }
  return cards
}
