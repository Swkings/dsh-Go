import { translatedLabels, tr } from "../i18n"
import * as service from "../../bindings/github.com/Swkings/dsh-Go/internal/desktop/service"
import { errorText } from "../ui"
import { maskSecrets } from "../privacy"

export type Kind = "theme" | "pet"
export type Title = { zh?: string; en?: string }
export interface Entry {
  kind: Kind
  id: string
  title: Title
  version: string
  minApp: string
  author: string
  license: string
  source: string
  tags: string[] | null
  description: string
  sha256: string
  size: number
  category?: string
  updatedAt?: string
  publishedAt?: string
  preview: boolean
  unavailable?: string
  installed: boolean
  active: boolean
  installedVersion?: string
  installedHash?: string
  builtin?: boolean
  publishable?: boolean
}

export interface Detail {
  entry: Entry
  assets: Record<string, string>
  manifest: Record<string, unknown>
  importId?: string
}

export function titleOf(entry: Entry) {
  const { zh, en } = entry.title
  return maskSecrets((document.documentElement.lang.startsWith("zh") ? zh || en : en || zh) || entry.id)
}

export function targetOf({ kind, id, sha256 }: Entry) {
  return { kind, id, sha256 }
}

// Only raster data from the validated package may be decoded by the WebView.
export function raster(value?: string) {
  return value && /^data:image\/(png|webp|gif);base64,[a-zA-Z0-9+/]+=*$/.test(value) ? value : ""
}

export async function workshopCall<T>(
  action: string,
  args: Record<string, unknown> = {},
  signal?: AbortSignal,
): Promise<T> {
  signal?.throwIfAborted()
  const request = service.Workshop({ action, ...args })
  const stop = () => {
    void request.cancel()
  }
  signal?.addEventListener("abort", stop, { once: true })
  try {
    return (await request) as T
  } finally {
    signal?.removeEventListener("abort", stop)
  }
}

const problems = translatedLabels({
  workshop_network: "无法连接工坊，请检查网络后重试。",
  workshop_timeout: "连接工坊超时，请稍后重试。",
  workshop_bad_response: "工坊返回的数据不符合要求。",
  workshop_bad_catalog: "公开目录未通过校验。",
  workshop_bad_pack: "资源包不符合主题或桌宠格式。",
  workshop_untrusted_origin: "工坊地址没有通过安全检查。",
  workshop_catalog_rollback: "目录来自旧版本，请稍后刷新。",
  workshop_stale: "当前显示的是缓存，请刷新目录后再下载。",
  workshop_catalog_changed: "作品已更新，请刷新目录后重新核对。",
  workshop_not_found: "作品已移除，请刷新列表。",
  workshop_version_withdrawn: "这个版本已经撤回，无法再安装。",
  workshop_version_rewritten: "同一版本的内容发生变化，已阻止安装。",
  workshop_min_app: "需要更新应用才能安装。",
  workshop_app_too_old: "此版本暂不支持该资源的大小。",
  workshop_storage: "无法读写本机资源库，请检查可用空间和权限。",
  workshop_sha_mismatch: "文件摘要不匹配，已停止安装。",
  workshop_size_mismatch: "文件大小不匹配，已停止安装。",
  workshop_builtin: "内置资源不能被替换或卸载。",
  workshop_file_unavailable: "当前平台不支持本地文件操作。",
  workshop_export_exists: "目标文件已存在，请另选文件名。",
  workshop_install_conflict: "本机资源刚刚发生变化，请刷新后重新核对。",
  workshop_downgrade: "本机已安装更新版本，不支持降级。",
  workshop_busy: "工坊正在处理另一个请求，请稍后再试。",
  "vault/unavailable": "系统安全存储不可用，请检查是否已解锁。",
  workshop_login_expired: "登录代码已过期，请重新登录。",
  workshop_login_denied: "GitHub 授权已取消。",
  workshop_account_unconfigured: "此工坊尚未配置 GitHub 登录。",
  workshop_account_auth_required: "请重新登录工坊。",
  workshop_account_auth_invalid: "请重新登录工坊。",
  workshop_account_unavailable: "暂时无法验证 GitHub 身份，请稍后重试。",
  workshop_account_origin: "工坊账号来源不匹配，已停止请求。",
  workshop_bad_metadata: "请核对作品信息、版本、HTTPS 来源和许可。ID 仅限小写字母、数字和单个连字符，最长 40 位。",
  workshop_body_too_large: "投稿包超过工坊大小限制。",
  workshop_submission_changed: "续传文件缺失或已更改，已停止上传。",
  workshop_preview_unsupported: "此封面不可用，请取消生成公开封面。",
  workshop_submission_state: "投稿状态已改变，请重新核对。",
  workshop_upload_disabled: "工坊暂未开放投稿。",
  workshop_rate_limited: "请求过于频繁，请稍后重试。",
  workshop_result_unknown: "无法确认操作结果，请查询原投稿，避免重复提交。",
  workshop_pending_submission: "请先处理未完成的投稿。",
  workshop_bad_reason: "请填写撤回原因，最多 2000 个字符。",
  workshop_cancelled: "已取消。",
})

export function explain(error: unknown) {
  const code = errorText(error)
  return (
    problems[code] ||
    (/^[A-Za-z0-9_/-]+$/.test(code) ? tr("操作未完成（{0}）", code) : tr("操作未完成，请刷新后重试。"))
  )
}
