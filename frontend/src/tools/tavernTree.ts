import { TavernTree } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { TreeNode } from "../../bindings/github.com/Swkings/dsh-Go/internal/tavern/models"
import { tr } from "../i18n"
import { maskSecrets } from "../privacy"
import { button, el } from "../ui"
import { tavernError } from "./tavernError"
import "./tavernTree.css"

// As on the Dart branch page, indent the alternatives before continuing down
// the selected path. A long conversation must not consume the JS call stack.
function* readingOrder(nodes: TreeNode[]) {
  const children = new Map<number, TreeNode[]>()
  for (const n of nodes) {
    const siblings = children.get(n.parent)
    if (siblings) siblings.push(n)
    else children.set(n.parent, [n])
  }
  const pending: [TreeNode, number][] = []
  function fork(parent: number, level: number) {
    const ways = children.get(parent)
    if (!ways) return
    const main = ways.find(n => n.current) ?? ways[0]
    if (parent) pending.push([main, level])
    for (let i = ways.length - 1; i >= 0; i--) {
      if (ways[i] !== main) pending.push([ways[i], parent ? level + 1 : 0])
    }
    if (!parent) pending.push([main, level])
  }
  fork(0, 0)
  while (pending.length) {
    const item = pending.pop()!
    yield item
    fork(item[0].node, item[1])
  }
}

function speaker(n: TreeNode) {
  if (n.role === "system") return tr("系统")
  if (n.role === "narrator" && (!n.speaker || n.speaker === "System")) return tr("旁白")
  return maskSecrets(n.speaker) || (n.role === "user" ? tr("我") : tr("角色"))
}

type Operation = "select" | "hide" | "restore"

export function showTree(
  dialog: HTMLDialogElement,
  cardID: string,
  id: string,
  current: () => boolean,
  change: (target: number, op: Operation) => Promise<void>,
  jump: (target: number) => void,
) {
  dialog.classList.add("tavern-tree")
  const info = el("p", "muted", tr("点选消息切换分支。隐藏后，这条消息不再作为聊天历史发送，可在这里恢复。角色设定等处的副本仍可能发送。"))
  const state = el("p", "muted")
  state.setAttribute("role", "status")
  const list = el("ol", "tavern-tree-list")
  const retry = button(tr("刷新"))
  dialog.append(info, state, list, retry)
  const active = () => dialog.open && current()
  dialog.oncancel = e => {
    if (dialog.inert) e.preventDefault()
  }
  async function act(n: TreeNode, op: Operation) {
    if (!active() || dialog.inert) return
    dialog.inert = true
    state.textContent = tr("正在处理…")
    try {
      await change(n.node, op)
      if (!active()) return
      if (op === "select") {
        dialog.close()
        jump(n.node)
      } else {
        await load(n.node)
      }
    } catch (e) {
      if (active()) {
        state.className = "problem"
        state.textContent = tavernError(e)
      }
    } finally {
      dialog.inert = false
    }
  }

  function item(n: TreeNode, level: number) {
    const li = el("li", "tavern-tree-item")
    li.dataset.node = String(n.node)
    li.dataset.current = String(n.current)
    li.dataset.hidden = String(n.hidden)
    li.style.setProperty("--level", String(level))
    const go = button("", undefined, "tavern-tree-go")
    go.disabled = n.hidden || n.role === "system"
    const title = [
      speaker(n),
      n.siblingCount > 1 ? n.siblingIndex + 1 + "/" + n.siblingCount : "",
      maskSecrets(n.label),
    ]
    const meta = [n.current ? tr("当前分支") : "", n.hidden ? tr("已隐藏") : "", maskSecrets(n.at)]
    go.append(
      el("strong", "", title.filter(Boolean).join(" · ")),
      el("span", "", maskSecrets(n.preview)),
      el("small", "", meta.filter(Boolean).join(" · ")),
    )
    if (!go.disabled) go.onclick = () => act(n, "select")
    li.append(go)
    if (n.role !== "system") {
      const toggle = button(
        n.hidden ? tr("恢复") : tr("隐藏"),
        undefined,
        n.hidden ? "tavern-tree-restore" : "tavern-tree-hide",
      )
      toggle.onclick = () => act(n, n.hidden ? "restore" : "hide")
      li.append(toggle)
    }
    return li
  }

  async function load(focus?: number) {
    retry.hidden = true
    state.className = "muted"
    state.textContent = tr("正在加载…")
    try {
      const tree = await TavernTree(cardID, id)
      if (!active()) return
      const rows = document.createDocumentFragment()
      for (const [node, level] of readingOrder(tree ?? [])) rows.append(item(node, level))
      const offset = list.scrollTop
      list.replaceChildren(rows)
      state.textContent = tree?.length ? "" : tr("这段对话还没有消息。")
      list.scrollTop = offset
      if (focus !== undefined) {
        dialog.inert = false
        list.querySelector<HTMLButtonElement>(`[data-node="${focus}"] button:enabled`)?.focus()
      }
    } catch (e) {
      if (!active()) return
      list.replaceChildren()
      state.className = "problem"
      state.textContent = tavernError(e)
      retry.hidden = false
    }
  }
  retry.onclick = () => load()
  dialog.showModal()
  void load()
}
