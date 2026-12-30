import { Live2D } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { tr, translatedLabels } from "../i18n"
import { maskSecrets } from "../privacy"
import { el } from "../ui"
import { action, confirmAction, row } from "./common"
import { liveStage } from "./live2dStage"
import "./live2d.css"

const errors = translatedLabels({
  notAPack: "文件打不开，可能损坏了或不是素材包。",
  unsafePath: "包里含不安全的文件或路径，已取消导入。",
  forbiddenFile: "包里含不安全的文件或路径，已取消导入。",
  tooLarge: "素材包太大了。",
  runtimeMismatch: "素材包里的运行库和当前 App 版本不兼容。",
  noRuntime: "本机没有 Live2D 运行库，请先导入包含运行库的完整素材包。",
  noModel: "包里没找到 Live2D 模型（.model3.json），请把整个模型文件夹打成 zip 再导入。",
  legacyModel: "不支持 Cubism 2 模型。请导入 Cubism 3 或更高版本的 .moc3 模型。",
  storage: "无法读写本机素材，请检查存储空间和权限。",
  invalidModel: "模型数据、文件引用或贴图无效，请检查素材包。",
  unsupportedMoc: "此版本的 .moc3 与当前运行库不兼容。",
  notInstalled: "本机未安装此模型，请重新检查。",
  unavailable: "Live2D 舞台暂时不可用。",
  busy: "舞台正在使用中，请先关闭舞台再重试。",
  stale: "本机素材已更改，请刷新并重新确认。",
})

interface Character {
  key: string
  name: string
  author: string
  ticket: string
}

interface Pack {
  shelf?: Character[]
  installed: boolean
  revision?: string
  name?: string
  author?: string
  license?: string
  source?: string
  problem?: string
}

export function live2d(cardID: string, interact?: (type: string) => Promise<void>) {
  const element = el("section", "live2d")
  const title = tr("Live2D 舞台")
  const controls = el("div", "tool-row")
  const info = el("div", "live2d-info")
  const problem = el("p", "problem")
  problem.setAttribute("role", "alert")
  const status = el("p", "muted")
  status.setAttribute("role", "status")
  const stage = liveStage(status, () => void close(true), interact)
  element.append(controls, info, stage.screen, status, problem)
  let active = true
  let busy = false
  let pack: Pack | undefined
  let ticket = ""
  let dialog: HTMLDialogElement | undefined
  let pendingImport: ReturnType<typeof Live2D> | undefined

  function draw() {
    controls.replaceChildren()
    info.replaceChildren()
    if (!pack) {
      controls.append(action(problem.textContent ? tr("重试") : title, () => run("info")))
      return
    }
    controls.append(el("strong", "", title))
    if (ticket) {
      controls.append(action(tr("关闭舞台"), () => close()))
      if (interact) info.append(el("small", "muted", tr("摸头、拥抱和使用物件会更新当前主机的伙伴状态。")))
      return
    }
    const { installed, name, author, license, source } = pack
    if (installed && !pack.problem) {
      controls.append(action(tr("打开舞台"), () => run("open"), "primary"))
      if (!cardID) controls.append(action(tr("添加角色"), () => run("add")))
    }
    controls.append(
      action(installed ? tr("替换素材包") : tr("导入素材包"), () =>
        installed ? confirm("import") : run("import"),
      ),
    )
    if (installed) controls.append(action(tr("移除素材"), () => confirm("remove"), "danger"))
    controls.append(
      action(tr("收起"), () => {
        pack = undefined
        problem.textContent = ""
        draw()
      }),
    )
    if (!installed) {
      info.append(el("p", "muted", tr("请选择有权使用的 Live2D 素材包（ZIP），仅安装在本机。")))
      drawShelf(pack)
      return
    }
    info.append(el("bdi", "", name ? maskSecrets(name) : tr("已安装")))
    if (pack.problem)
      info.append(el("p", "problem", errors[pack.problem.replace(/^live2d\//, "")] ?? errors.invalidModel))
    for (const [label, value] of [
      [tr("作者"), author],
      [tr("许可证"), license],
      [tr("来源"), source],
    ]) {
      if (!value) continue
      const credit = el("small", "muted", label + " · ")
      credit.append(el("bdi", "", maskSecrets(value)))
      info.append(credit)
    }
    drawShelf(pack)
  }

  function drawShelf(current: Pack) {
    if (cardID) return
    if (current.installed && !current.problem)
      info.append(el("small", "muted", tr("添加角色会保留当前素材。替换只覆盖当前角色的素材。")))
    if (!current.shelf?.length) return
    info.append(el("strong", "", tr("其他角色")))
    for (const character of current.shelf) {
      // Local ZIPs can have identical names and authors.
      const name = maskSecrets(
        [character.name, character.author, character.key.slice(0, 6)].filter(Boolean).join(" · "),
      )
      const line = row(el("bdi", "", name))
      if (!current.problem) line.append(action(tr("切换角色"), () => run("activate", character.ticket)))
      line.append(
        action(
          tr("移除素材"),
          () => {
            if (!active || busy || pack !== current) return
            const modal = confirmAction(
              tr("移除「{0}」？", name),
              tr("只删除这个角色在本机的素材，不会删除聊天记录。"),
              async () => {
                if (!active || !modal.open || pack !== current || ticket) return
                modal.close()
                await run("removeShelved", character.ticket)
              },
            )
            dialog = modal
          },
          "danger",
        ),
      )
      for (const button of line.querySelectorAll("button"))
        button.setAttribute("aria-label", button.textContent + " · " + name)
      info.append(line)
    }
  }

  function confirm(operation: "import" | "remove") {
    if (!active || busy || !pack) return
    const current = pack
    const modal = confirmAction(
      operation === "remove" ? tr("移除素材") : tr("替换素材包"),
      tr("将更改本机素材「{0}」，不会删除聊天记录。", maskSecrets(current.name || title)),
      async () => {
        if (!active || !modal.open || current !== pack || ticket) return
        modal.close()
        await run(operation)
      },
    )
    dialog = modal
  }

  function report(error: unknown) {
    const code = /live2d\/(\w+)/.exec(error instanceof Error ? error.message : String(error))?.[1]
    if (code === "stale" || code === "notInstalled") pack = undefined
    if (code !== "cancelled") problem.textContent = errors[code ?? ""] ?? errors.unavailable
  }

  async function close(failed = false) {
    if (!ticket) return
    stage.stop()
    if (failed) problem.textContent = tr("模型加载失败，请重试或重新导入素材包。")
    controls.inert = info.inert = true
    const token = ticket
    ticket = ""
    try {
      await Live2D("close", cardID, token)
    } catch (e) {
      if (active) {
        ticket = token
        report(e)
      }
    } finally {
      if (active) {
        controls.inert = info.inert = false
        draw()
      }
    }
  }

  async function run(
    operation: "info" | "open" | "import" | "remove" | "add" | "activate" | "removeShelved",
    selection?: string,
  ) {
    if (!active || busy || ticket) return
    busy = controls.inert = info.inert = true
    problem.textContent = ""
    status.textContent = tr("正在加载…")
    try {
      if (operation === "open") {
        const result = await Live2D("open", cardID, pack!.revision!)
        if (!result?.ticket) throw new Error("live2d/unavailable")
        ticket = result.ticket
        // Opening allocates a native lease even if the user has since navigated away.
        if (!active) return await close()
        stage.start(result.url)
      } else {
        if (operation !== "info") {
          const request = Live2D(operation, cardID, selection ?? pack!.revision ?? "")
          if (operation === "import" || operation === "add") pendingImport = request
          const changed = await request
          if (!active || changed?.cancelled) return
          pack = undefined
        }
        const result = await Live2D("info", cardID, "")
        if (!active) return
        if (!result || (result.installed && !result.revision)) throw new Error("live2d/unavailable")
        pack = result as Pack
      }
    } catch (error) {
      if (active) {
        report(error)
        if (ticket) await close()
      }
    } finally {
      pendingImport = undefined
      busy = controls.inert = info.inert = false
      if (active) {
        if (!ticket) status.textContent = ""
        draw()
      }
    }
  }
  draw()

  function dispose() {
    active = false
    dialog?.close()
    void pendingImport?.cancel()
    void close()
  }
  return { element, dispose, cue: stage.cue, update: stage.update }
}
