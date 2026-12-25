import { tr } from "../i18n"
import { Bot as BotIcon } from "lucide"
import { Bots, ChangeBot } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import type { Bot, BotTeam } from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/models"
import { rpc } from "../api"
import type { Tool } from "../shell"
import { el, errorText, modal, notify } from "../ui"
import { action, card, confirmAction, field, row } from "./common"
import "./bots.css"

function owner(team: BotTeam, bot?: Bot) {
  return { boot: team.boot, id: bot?.id, sessionId: bot?.sessionId }
}

function editor(team: BotTeam, reload: () => Promise<void>, bot?: Bot) {
  const dialog = modal(bot ? tr("编辑 Bot") : tr("创建 Bot"))
  dialog.classList.add("bot-editor")
  const name = field(tr("名称"), "text", bot?.name)
  const role = field(tr("角色"), "text", bot?.role)
  const instructions = el("textarea")
  instructions.placeholder = tr("给 Bot 的指令")
  instructions.value = bot?.instructions ?? ""
  const models = el("select")
  models.setAttribute("aria-label", tr("选择模型"))
  models.add(new Option(tr("未指定模型"), ""))
  for (const model of team.models ?? []) {
    const hint = [model.providerName, model.name || model.ref, model.needsKey && tr("需配置密钥")]
      .filter(Boolean)
      .join(" · ")
    models.add(new Option(hint, model.ref))
  }
  if (bot?.model) {
    if (!team.models?.some(m => m.ref === bot.model)) models.add(new Option(bot.model, bot.model))
    models.value = bot.model
  }
  const error = el("p", "problem")
  const save = action(
    tr("保存"),
    async () => {
      if (!name.value.trim()) {
        name.focus()
        return
      }
      try {
        await ChangeBot({
          action: bot ? "update-bot" : "create-bot",
          ...owner(team, bot),
          name: name.value.trim(),
          role: role.value.trim(),
          instructions: instructions.value,
          model: models.value,
        })
        dialog.close()
        await reload()
      } catch (e) {
        error.textContent = errorText(e)
      }
    },
    "primary",
  )
  dialog.append(name, role, instructions, models, error, row(save))
  dialog.showModal()
}

interface BotPlugin {
  name?: string
  moduleName?: string
  entryId?: string
  installed?: boolean
  enabled: boolean
  readOnlyReason?: string
}

async function pluginControl(head: HTMLElement, reload: () => Promise<void>) {
  try {
    const bundles = await rpc<BotPlugin[]>("pluginManager/listBundles")
    const bundle = bundles.find(item => item.name === "ds-bot" && item.installed)
    const item =
      bundle ?? (await rpc<BotPlugin[]>("pluginManager/listPlugins")).find(p => p.moduleName === "ds-bot")
    if (!item || item.readOnlyReason) return
    const enabled = !item.enabled
    const label = enabled ? tr("启用插件") : tr("停用插件")
    head.append(
      action(label, () =>
        confirmAction(label + "？", tr("将更改本主机上所有设备的 DS Bot 可用性。"), async () => {
          const result = bundle
            ? await rpc("pluginManager/setBundleEnabled", { name: bundle.name, enabled })
            : await rpc("pluginManager/setPluginEnabled", { id: item.entryId, enabled })
          if (result.application === "restart-required") notify(tr("需要重启主机后生效"))
          else if (result.application !== "applied") throw new Error(result.error?.code || result.application)
          await reload()
        }),
      ),
    )
  } catch (e) {
    head.append(el("small", "muted", tr("插件管理不可用 · {0}", errorText(e))))
  }
}

export const bots: Tool = {
  id: "bots",
  label: "DS Bot",
  icon: BotIcon,
  requiresConnection: true,
  mount(root, ctx) {
    const menu = el("div")
    const list = el("div", "tool-list")
    root.append(menu, list)
    let generation = 0

    function panel(team: BotTeam, bot: Bot) {
      const item = card(
        bot.name,
        [bot.role, bot.model, bot.main && tr("主 Bot"), bot.waiting && tr("等待模型"), bot.working && tr("工作中")]
          .filter(Boolean)
          .join(" · "),
      )
      const controls = row(action(tr("打开对话"), () => ctx.openSession(bot.sessionId)))
      item.append(controls)
      if (team.readOnly) return item
      const mutate = async (cmd: string) => {
        await ChangeBot({ ...owner(team, bot), action: cmd })
        await load()
      }
      if (bot.working) controls.append(action(tr("停止当前回合"), () => mutate("stop"), "danger"))
      controls.append(
        action(tr("编辑"), () => editor(team, load, bot)),
        action(bot.main ? tr("取消主 Bot") : tr("设为主 Bot"), () => mutate(bot.main ? "unmain" : "main")),
        action(tr("复制配置"), () => mutate("duplicate-bot")),
        action(
          tr("删除"),
          () =>
            confirmAction(tr("删除 {0}？", bot.name), tr("将在主机上永久删除这个 Bot。"), () =>
              mutate("delete-bot"),
            ),
          "danger",
        ),
      )
      const message = field(tr("向 {0} 发送消息", bot.name))
      const send = action(
        tr("发送并打开"),
        async () => {
          if (!message.value.trim()) {
            message.focus()
            return
          }
          await ChangeBot({ action: "send", ...owner(team, bot), text: message.value })
          if (item.isConnected) ctx.openSession(bot.sessionId)
        },
        "primary",
      )
      message.onkeydown = e => {
        if (e.key === "Enter" && !e.isComposing) send.click()
      }
      const folder = el("details")
      const path = field(tr("工作目录，留空恢复默认"), "text", bot.workDir)
      folder.append(
        el("summary", "muted", tr("工作目录")),
        row(
          path,
          action(tr("应用目录"), async () => {
            await ChangeBot({ action: "folder", ...owner(team, bot), workDir: path.value })
            await load()
          }),
        ),
      )
      item.append(row(message, send), folder)
      return item
    }

    async function load() {
      const current = ++generation
      const head = row(
        el("strong", "", "DS Bot"),
        action(tr("刷新"), load),
        action(tr("管理插件"), () => ctx.open("plugins")),
      )
      menu.replaceChildren(head)
      list.replaceChildren(el("p", "muted", tr("正在连接 DS Bot…")))
      try {
        const team = await Bots()
        if (current !== generation) return
        list.replaceChildren()
        void pluginControl(head, load)
        if (team.availability !== "ready") {
          const tip = card(
            team.availability === "missing" ? tr("当前主机未启用 DS Bot") : tr("此版本不支持移动端 API"),
            tr("请在主机上安装支持移动端 API 的 ds-bot，并在 Web 配置中启用。"),
          )
          tip.append(el("pre", "", "dsh plugin --profile web add ds-bot"))
          list.append(tip)
          return
        }
        head.append(el("small", "muted", [team.version, team.readOnly && tr("只读")].filter(Boolean).join(" · ")))
        if (!team.readOnly) head.append(action(tr("创建 Bot"), () => editor(team, load), "primary"))
        for (const bot of team.bots ?? []) list.append(panel(team, bot))
        if (!list.children.length) list.append(el("p", "muted", tr("还没有 Bot")))
      } catch (e) {
        if (current === generation) list.replaceChildren(el("p", "problem", errorText(e)))
      }
    }
    void load()
    return () => {
      generation++
    }
  },
}
