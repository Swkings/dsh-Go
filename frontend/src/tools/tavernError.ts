import { tr, translatedLabels } from "../i18n"
import { errorText, notify } from "../ui"
import { action } from "./common"

const knownErrors = translatedLabels({
  "tavern/invalid-lorebook": "无法解析世界书，请检查 JSON 文件。",
  "tavern/pack-card-unsupported": "当前角色卡或玩法包组合不支持合并导出。",
  "tavern/pack-card-media": "请确认允许复制必需的图片，且图片格式受支持。",
  "tavern/pack-card-selection": "请重新检查所选资源，勾选全部必需项。",
  "tavern/pack-card-stale": "角色卡或玩法包已变更，请重新读取并预览。",
  "tavern/pack-card-empty": "此范围没有可合并的玩法声明或资源。",
  "tavern/pack-draft-empty": "没有玩法声明时，请至少选择一本世界书或一张图片。",
  "tavern/card-draft-stale": "草稿或原卡已变更，请重新打开草稿核对。",
  "tavern/pack-draft-stale": "导出的来源或选项已更改，请重新预览。",
  "tavern/pack-draft-selection": "无法核对所选变更。请重新打开草稿并检查修订。",
  "tavern/pack-draft-dependency": "请勾选所需的前置变更，或取消依赖它的变更。",
  "tavern/pack-draft-media": "无法核对所选图片，请重新检查可用媒体并预览。",
  "tavern/pack-draft-schema": "请检查状态路径。路径必须存在，不能重复或相互包含。",
  "tavern/pack-invalid": "玩法包格式无效，请检查 .dshpack 文件。",
  "tavern/pack-book-identity": "玩法包和已有世界书的标识冲突。请停用其中一个来源后重试。",
  "tavern/pack-limit": "玩法包或其中的资源超出限制。",
  "tavern/pack-missing": "找不到这个版本或资源，请刷新。",
  "tavern/pack-version-conflict": "同一玩法包的这个版本已有不同内容，请更换版本号。",
  "tavern/pack-revision-conflict": "玩法包已变更，请重新核对后再操作。",
  "tavern/pack-operation-conflict": "操作标识已用于另一项更改，请重新确认。",
  "tavern/pack-storage": "无法读写玩法包，请检查可用空间和权限。",
  "tavern/pack-timer-policy": "世界书的持续或冷却设置已变更。请重置此绑定的一次性记录，或添加新绑定。",
  "tavern/pack-binding-missing": "找不到此绑定，请刷新。",
  "tavern/pack-unavailable": "此版本不可用，请选择其他版本。",
  "tavern/pack-scope": "绑定范围无效，请重新选择角色或对话。",
  "tavern/pack-edit": "绑定更改无效，请检查版本和顺序。",
  "tavern/pack-cast-invalid": "角色导入引用无效。",
  "tavern/pack-cast-missing": "找不到角色导入记录。",
  "tavern/pack-cast-pending": "角色导入尚未确认。",
  "tavern/pack-cast-mismatch": "角色导入来源与玩法包或成员不一致。",
  "tavern/state-header-conflict": "原文件的同名字段与自动更新设置冲突，无法导出当前分支。",
  "tavern/state-stale": "状态已变更，请刷新后重新核对。",
  "tavern/state-protected": "此对话含受保护的内容，无法查看或修改状态。",
  "tavern/state-invalid": "请检查角色卡的状态定义和规则。",
  "tavern/script-no-sent-listener": "脚本未监听 MESSAGE_SENT，本次未写入变量。",
  "tavern/script-no-listener": "脚本未监听 MESSAGE_RECEIVED，本次未写入变量。",
  "tavern/script-failed": "脚本运行失败，请检查源码和使用的命令。",
  "tavern/script-timeout": "脚本运行超时，已停止。",
  "tavern/script-stale": "脚本已变更，请刷新后重新确认。",
  "tavern/script-protected": "此对话含受保护的内容，无法运行脚本。",
  "tavern/script-panel-group": "脚本面板仅支持单聊。",
  "tavern/script-limit": "脚本或运行数据超出限制。",
  "tavern/invalid-script": "脚本格式无效，请检查脚本 JSON。",
  "tavern/unknown-script": "找不到脚本，请刷新。",
  "tavern/invalid-script-order": "脚本顺序无效，请刷新后重试。",
  "tavern/invalid-parameters": "生成参数无效，请检查数值和长度。",
  "tavern/group-host-in-use": "请先删除该角色主持的群聊，再删除角色。",
  "tavern/chat-not-found": "找不到这段对话，请重新打开酒馆。",
  "tavern/invalid-id": "角色或对话已变更，请重新打开酒馆。",
  "tavern/storage": "无法读写本机资源库，请检查可用空间和权限。",
  "tavern/deletion-unavailable": "此分支暂时无法恢复。",
  "tavern/unknown-branch": "消息已变更，请重新打开对话。",
  "tavern/group-title": "请输入群名。",
  "tavern/group-members": "请检查发言名单中的角色和顺序。",
  "tavern/group-limit": "每轮发言人数至少为 1。",
  "tavern/group-talkativeness": "话量须在 0% 到 100% 之间。",
  "tavern/group-activation": "请选择轮流方式。",
  "tavern/group-model": "请检查成员的模型设置。",
  "tavern/group-speaker": "该角色不可用，请重新点名。",
  "tavern/director-failed": "导演生成失败，请重试。",
  "tavern/director-memory-unavailable": "当前对话没有可用的导演记忆。",
  "tavern/remember-stale": "提案或对话已变化，请刷新后重新核对。",
  "tavern/remember-unavailable": "当前分支无法执行此记忆操作。",
  "tavern/roll-stale": "对话或掷骰授权已变化，请刷新后重新核对。",
  "tavern/roll-unavailable": "当前分支无法使用掷骰。",
  "tavern/roll-budget": "掷骰已达到本轮请求上限，已停止生成。",
  "tavern/roll-protocol": "无法完整回传本批工具调用，已停止生成。",
  "tavern/roll-conflict": "掷骰请求与已有记录冲突，已停止生成。",
  "tavern/roll-unresolved": "无法确认掷骰结果，已停止生成。请先核对对话。",
  "tavern/director-pack-state-unavailable": "当前分支无法授权玩法包事件修改状态。",
  "tavern/director-pack-state-stale": "状态定义或玩法包事件已变化，请重新核对并授权。",
  "tavern/director-pack-prompts-unavailable": "当前分支没有可授权的玩法包事件提示。",
  "tavern/director-pack-prompts-stale": "玩法包或事件规则已变化，请重新核对并授权。",
  "tavern/director-cadence": "请输入 1 到 1000 之间的整数。",
  "tavern/director-protected": "角色设定含受保护的内容，无法发送给导演模型。",
  "tavern/director-input-limit": "导演输入超过 1 MiB，请缩短角色设定或可见历史。",
  "tavern/invalid-director-input": "导演输入无效，请检查角色设定和当前人设。",
  "tavern/invalid-director-output": "导演模型返回的格式无效，请重试或更换模型。",
  "tavern/group-not-found": "找不到群聊，请重新打开对话。",
})

// Native file errors can contain a private staging path.
// Only known codes and HTTP status numbers belong in a user-facing message.
export function tavernError(error: unknown, format?: "codes-only") {
  const code = error instanceof Error ? error.message : String(error)
  if (knownErrors[code]) return knownErrors[code]
  if (import.meta.env.MODE !== "ohos" && format !== "codes-only") {
    if (code === "tavern/chat-busy") return tr("会话正在处理另一项操作，请稍后重试。") + " (" + code + ")"
    return errorText(error)
  }
  switch (code) {
    case "ohos/bridge-unavailable":
    case "ohos/unsupported":
    case "ohos/encoding":
    case "ohos/invalid-response":
    case "ohos/invalid-arguments":
      return errorText(error)
    case "share/dialog":
      return tr("无法打开文件选择器。")
    case "share/read":
      return tr("无法读取所选文件，请检查文件是否仍可访问。")
    case "share/write":
      return tr("无法保存文件，请检查可用空间和写入权限。")
    case "tavern/no-header":
    case "tavern/invalid-card":
    case "tavern/unsupported-card":
    case "tavern/invalid-jsonl":
    case "tavern/invalid-utf8":
      return tr("文件校验失败")
    case "tavern/chat-busy":
      return tr("会话正在处理另一项操作，请稍后重试。")
    case "tavern/invalid-endpoint":
    case "tavern/https-required":
    case "tavern/model-unreachable":
      return tr("请检查模型地址、名称和密钥。")
    case "tavern/invalid-model-reply":
    case "tavern/stream-interrupted":
      return tr("操作未完成（{0}）", code)
  }
  const http = /^tavern\/model-http-(\d{3})$/.exec(code)
  if (http) return tr("操作未完成（{0}）", "HTTP " + http[1])
  return tr("酒馆操作失败，请检查数据后重试。")
}

export const tavernAction: typeof action = (label, run, style) => {
  if (import.meta.env.MODE !== "ohos") return action(label, run, style)
  return action(
    label,
    async () => {
      try {
        await run()
      } catch (error) {
        notify(tavernError(error))
      }
    },
    style,
  )
}
