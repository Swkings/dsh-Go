import { FileText, Folder, X } from "lucide"
import {
  DownloadFile,
  PreviewImage,
  Tool as call,
} from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { subscribe } from "../api"
import { locale, tr } from "../i18n"
import { showPullRequest } from "./pullRequest"
import { maskSecrets } from "../privacy"
import type { Tool } from "../shell"
import { button, copyButton, el, errorText, iconButton } from "../ui"
import { action, field, row, sessionSelect } from "./common"
import "./workspaceFiles.css"

type Target = { workspaceFileScopeId: string; path: string }
type Frame = { kind: "ready" } | { kind: "change"; change: { absent?: boolean } }
type Entry = { type: string; name: string; size?: number }
type Match = { kind: string; path: string }
type TextFile = { text: string; lines: number; eof: boolean; version: string }

function relative(path: string) {
  return typeof path === "string" && !!path && !/^(?:[a-z]:|[/\\])|(?:^|[/\\])\.\.(?:[/\\]|$)/i.test(path)
}

// Subscribe before the first read, but don't block browsing on an older host.
function follow(target: Target, file: boolean, status: HTMLElement, reload: () => void, gone: () => void) {
  let active = true
  let waiting = true
  let debounce: number
  const first = () => {
    if (!waiting) return
    waiting = false
    clearTimeout(fallback)
    if (!status.textContent) status.textContent = tr("手动刷新")
    reload()
  }
  const fallback = window.setTimeout(first, 600)
  const ended = () => {
    if (!active) return
    status.textContent = tr("手动刷新")
    first()
  }
  const stop = subscribe<Frame>(
    "workspaceFiles/changes",
    target,
    frame => {
      if (!active) return
      if (frame.kind === "ready") {
        status.textContent = tr("实时更新")
        if (waiting) return first()
        // Late readiness and reconnects can both hide changes between reads.
      } else if (frame.kind !== "change") return
      else if (file && frame.change?.absent) {
        clearTimeout(debounce)
        gone()
        return
      }
      clearTimeout(debounce)
      debounce = window.setTimeout(reload, file ? 400 : 250)
    },
    ended,
    undefined,
    ended,
  )
  return () => {
    active = false
    clearTimeout(fallback)
    clearTimeout(debounce)
    stop()
  }
}

export const files: Tool = {
  id: "files",
  get label() {
    return tr("会话文件")
  },
  icon: FileText,
  get group() {
    return tr("开发")
  },
  requiresConnection: true,
  mount(root, ctx) {
    const head = row(el("h2", "", tr("浏览文件")))
    const search = field(tr("搜索工作区文件和文件夹"))
    search.setAttribute("role", "searchbox")
    search.enterKeyHint = "search"
    const clear = iconButton(tr("清除搜索"), X)
    const status = el("span", "muted")
    status.setAttribute("role", "status")
    const tools = row(
      search,
      clear,
      action("GitHub PR", () => showPullRequest(scope, session.signal)),
      status,
      action(tr("刷新"), () => show(true)),
    )
    tools.classList.add("workspace-search")
    tools.hidden = true
    const body = el("div", "tool-list workspace-files")
    root.append(head, tools, body)
    const order = new Intl.Collator(locale(), { numeric: true, sensitivity: "accent" })
    let scope = ""
    let session = new AbortController()
    let parts: string[] = []
    let file = false
    let composing = false
    let disposed = false
    let stopView: (() => void) | undefined

    function open(path: string[], preview = false) {
      parts = path
      file = preview
      search.value = ""
      show()
    }

    function show(immediate = false) {
      stopView?.()
      stopView = undefined
      body.replaceChildren()
      status.textContent = ""
      clear.hidden = !search.value
      if (!scope || composing || disposed) return
      const query = search.value.trim()
      const path = parts.join("/") || "."
      const target = { workspaceFileScopeId: scope, path }
      const content = el("div", "tool-list")
      const problem = el("p", "problem")
      problem.setAttribute("role", "alert")
      const save = action(tr("另存为"), async () => {
        if (await DownloadFile(target.workspaceFileScopeId, path)) ctx.notify(tr("文件已保存"))
      })
      if (!query) {
        const breadcrumbs = row(action(tr("根目录"), () => open([])))
        parts.forEach((part, i) =>
          breadcrumbs.append(
            action(maskSecrets(part), () => open(parts.slice(0, i + 1), file && i === parts.length - 1)),
          ),
        )
        if (file) breadcrumbs.append(save)
        body.append(breadcrumbs)
      }
      body.append(problem, content)
      content.append(el("p", "muted", tr("正在加载…")))

      let pending: ReturnType<typeof call> | undefined
      let again = false
      const cancel = () => {
        void pending?.cancel()
        pending = undefined
        again = false
      }
      const gone = () => {
        cancel()
        save.hidden = true
        problem.textContent = ""
        content.replaceChildren(el("p", "muted", tr("文件已移除。")))
      }

      function entry(name: string, directory: boolean, size?: number) {
        const b = button(maskSecrets(name), directory ? Folder : FileText, "file-row")
        b.name = b.textContent!
        if (directory) b.setAttribute("aria-label", b.name + "/")
        if (size != null) b.append(el("span", "", size.toLocaleString(locale()) + " B"))
        b.onclick = () => open(query ? name.split("/") : [...parts, name], !directory)
        return b
      }

      function matches(items: Match[] | null) {
        content.replaceChildren()
        for (const item of items ?? []) {
          if (relative(item?.path)) content.append(entry(item.path, item.kind === "directory"))
        }
        if (!content.childElementCount)
          content.append(
            el("p", "muted", items === null ? tr("此主机暂不支持文件搜索。") : tr("没有匹配的文件或文件夹")),
          )
      }

      function listing(data: { entries: Entry[]; truncated: boolean }) {
        const entries = data.entries.filter(item => relative(item?.name))
        entries.sort(
          (a, b) =>
            Number(b.type === "directory") - Number(a.type === "directory") || order.compare(a.name, b.name),
        )
        const focused = content.querySelector<HTMLButtonElement>(".file-row:focus")?.name
        const rows = entries.map(item => entry(item.name, item.type === "directory", item.size))
        content.replaceChildren(...rows)
        if (focused) rows.find(b => b.name === focused)?.focus({ preventScroll: true })
        if (!rows.length) content.append(el("p", "muted", tr("空目录")))
        if (data.truncated) content.append(el("p", "muted", tr("主机仅返回了部分文件")))
      }

      const image = /\.(?:png|jpe?g|gif|webp|bmp)$/i.test(path)
      const preview = el("pre")
      const more = action(tr("加载更多"), () => load(offset))
      let version = ""
      let offset = 1

      function text(page: TextFile, start: number) {
        if (start === 1) {
          version = page.version
          preview.textContent = page.text
          content.replaceChildren(
            row(
              copyButton(() => preview.textContent || ""),
              more,
            ),
            preview,
          )
        } else {
          if (version && page.version !== version) throw new Error(tr("文件已变化，请重新打开。"))
          preview.append("\n" + page.text)
        }
        offset = start + page.lines
        more.hidden = page.eof
      }

      async function load(start = 1) {
        // Coalesce invalidations during a slow listing or a paged read.
        if (pending) {
          again = true
          return
        }
        const request = query
          ? call("fileReferences/list", { agentId: scope, query })
          : !file
            ? call("workspaceFiles/list", target)
            : image
              ? PreviewImage(scope, path)
              : call("workspaceFiles/read", { ...target, range: { offset: start, limit: 500 } })
        pending = request
        try {
          const result = await request
          if (request !== pending) return
          problem.textContent = ""
          save.hidden = false
          if (query) matches(result)
          else if (!file) listing(result)
          else if (image) {
            const img = el("img", "file-preview")
            img.alt = maskSecrets(path)
            img.src = result
            content.replaceChildren(img)
          } else text(result, start)
        } catch (error) {
          if (request !== pending) return
          problem.textContent = errorText(error)
          if (start === 1) content.replaceChildren()
        }
        pending = undefined
        if (again) {
          again = false
          void load()
        }
      }

      if (query) {
        const timer = window.setTimeout(() => load(), immediate ? 0 : 180)
        stopView = () => {
          clearTimeout(timer)
          cancel()
        }
      } else {
        const stop = follow(target, file, status, load, gone)
        stopView = () => {
          stop()
          cancel()
        }
      }
    }

    clear.onclick = () => {
      search.value = ""
      show()
      search.focus()
    }
    search.addEventListener("compositionstart", () => {
      composing = true
      show()
    })
    search.addEventListener("compositionend", () => {
      composing = false
      show()
    })
    search.oninput = event => {
      if (!composing && !(event as InputEvent).isComposing) show()
    }
    search.onkeydown = event => {
      if (composing || event.isComposing) return
      if (event.key === "Escape" && search.value) clear.click()
      if (event.key === "Enter" && search.value.trim()) show(true)
    }
    void sessionSelect(id => {
      session.abort()
      session = new AbortController()
      scope = id
      composing = false
      tools.hidden = !id
      open([])
    })
      .then(select => {
        if (!disposed) head.append(select)
      })
      .catch(error => {
        if (!disposed) ctx.notify(errorText(error))
      })
    return () => {
      disposed = true
      session.abort()
      stopView?.()
    }
  },
}
