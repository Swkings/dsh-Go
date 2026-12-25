// @vitest-environment jsdom
import { expect, it, vi } from "vitest"
import { conversationText, redact, reviewExport } from "./export"

const save = vi.hoisted(() => vi.fn())
vi.mock("./api", () => ({ api: { saveConversation: save } }))

it("遮挡授权、Cookie、地址口令、登录链接和密钥块，同时保留普通文字", () => {
  const marker = "sensitive".repeat(5)
  for (const header of ["Authorization: Bearer ", "'Authorization' = 'Basic ", "proxy-authorization: bAsIc "]) {
    expect(redact(header + marker)).toBe(header + "••••••")
  }
  const samples = [
    "Cookie: a=" + marker + "; b=" + marker,
    "Set-Cookie: c=" + marker,
    "https://user:" + marker + "@example.test",
    "https://example.test/?token=" + marker + "&a=1",
    "dshgo://pair?v=1&s=" + marker,
    "-----BEGIN PRIVATE KEY-----\n" + marker + "\n-----END PRIVATE KEY-----",
    "-----BEGIN RSA PRIVATE KEY-----\n" + marker,
    'export MY_API_KEY="' + marker + " " + marker + '"',
    '{"password": "' + marker + '"}',
  ]
  for (const sample of samples) {
    expect(redact(sample)).not.toContain(marker)
    expect(redact(redact(sample))).toBe(redact(sample))
  }
  const plain = "maxTokens: 4096 /root/a TOKEN=$GITHUB_TOKEN Authorization: Bearer <token>"
  expect(redact(plain)).toBe(plain)
})

it("分享链接只保留公开地址，复核和再次导出时不泄露解密材料", () => {
  for (const prefix of ["https://go.chimneys.ai/c/0123456789#k=", "dshgo://go.dshtui.com/c/abcdefghij/#k="]) {
    const source = prefix + "a".repeat(43)
    expect(redact(source)).toBe(prefix + "••••••")
    expect(redact(redact(source))).toBe(redact(source))
    expect(conversationText("会话", [{ role: "user", seq: 1, text: source }])).not.toContain(source)
  }
})

it("门廊邀请在普通文字和导出的标题、正文、思考与工具结果中只保留公开地址", () => {
  const fragment = "v1." + ["0".repeat(20), "a".repeat(43), "_".repeat(43), "-".repeat(22)].join(".")
  for (const scheme of ["https", "DSHGO"]) {
    for (const host of ["go.chimneys.ai", "GO.DSHTUI.COM"]) {
      const prefix = scheme + "://" + host + "/f#"
      const link = prefix + fragment
      const safe = prefix + "••••••"
      expect(redact("邀请（" + link + "），[查看](" + link + ").")).toBe(
        "邀请（" + safe + "），[查看](" + safe + ").",
      )
      expect(redact(safe)).toBe(safe)
      const text = conversationText(
        link,
        [
          { role: "user", seq: 1, text: link },
          { role: "assistant", seq: 2, text: link, reasoning: link },
          { role: "tool", seq: 3, text: link },
        ],
        true,
        true,
      )
      expect(text.split(safe)).toHaveLength(6)
      expect(text).not.toContain("v1.")
    }
  }
  const plain = "https://go.chimneys.ai/f https://other.invalid/f#v1.example https://go.dshtui.com/foo#v1.example"
  expect(redact(plain)).toBe(plain)
})

it("常见服务商凭据与本机身份路径不会出现在输出中", () => {
  const prefixes = [
    "sk-",
    "AIza",
    "ghp_",
    "gho_",
    "ghu_",
    "ghs_",
    "ghr_",
    "github_pat_",
    "glpat-",
    "npm_",
    "hf_",
    "xoxa-",
    "xoxb-",
    "xoxp-",
    "xoxr-",
    "xoxs-",
    "sk_live_",
    "rk_test_",
    "whsec_",
  ]
  for (const prefix of prefixes)
    expect(redact(prefix + "2".repeat(35 + (prefix === "AIza" ? 0 : 1)))).toBe("••••••")
  for (const [prefix, count] of [
    ["AKIA", 16],
    ["ASIA", 16],
    ["LTAI", 12],
    ["AKID", 28],
  ] as const) {
    expect(redact(prefix + "X".repeat(count))).toBe("••••••")
  }
  const segment = "1".repeat(9)
  expect(redact(["eyJ" + segment, "eyJ" + segment, segment].join("."))).toBe("••••••")
  expect(redact("ls /home/alice/src /Users/bob C:\\Users\\Carol\\x")).toBe("ls ~/src ~ ~\\x")
  expect(redact("/data/user/0/io.github.app/files/a")).toBe("…/files/a")
})

it("导出不带附件、未选择的思考和工具。代码示例中的图像语法保持原文", () => {
  const messages = [
    {
      role: "assistant",
      seq: 1,
      text: "![alt](omit.png)\n~~~~\n~~~\n![keep](keep.png)\n~~~\n~~~~",
      reasoning: "我的思考",
    },
    { role: "tool", seq: 2, text: "工具调用" },
  ]
  const text = conversationText("/home/bob/test", messages)
  expect(text).toContain("~/test")
  expect(text).toContain("〔alt〕")
  expect(text).toContain("![keep](keep.png)")
  expect(text).not.toMatch(/omit|我的思考|工具调用/)
  expect(conversationText("会话", messages, true, true)).toMatch(/我的思考[\s\S]+工具调用/)
})

it("编辑和变更导出范围均重新复核。只有复核后才调用本地保存", async () => {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true
  }
  reviewExport("标题", [{ role: "user", text: "内容", seq: 1 }], true)
  const dialog = document.querySelector("dialog")!
  const preview = dialog.querySelector("textarea")!
  const checked = dialog.querySelector<HTMLInputElement>(".actions input")!
  const exportButton = dialog.querySelector<HTMLButtonElement>("button.primary")!
  expect(dialog.textContent).toContain("还有更早的消息")
  exportButton.click()
  expect(save).not.toHaveBeenCalled()
  checked.click()
  expect(exportButton.disabled).toBe(false)
  dialog.querySelector<HTMLInputElement>(".export-options input")!.click()
  expect(checked.checked).toBe(false)
  checked.click()
  preview.value = "编辑后 password=hidden"
  preview.dispatchEvent(new Event("input"))
  expect(checked.checked).toBe(false)
  checked.click()
  exportButton.click()
  expect(save).not.toHaveBeenCalled()
  expect(preview.value).toBe("编辑后 password=••••••")
  checked.click()
  save.mockResolvedValue(false)
  exportButton.click()
  await Promise.resolve()
  expect(save).toHaveBeenCalledExactlyOnceWith(preview.value)
  expect(dialog.open).toBe(true)
})

it("omits model notes, attachment bytes, internal references and private paths", () => {
  const text = conversationText("History", [
    {
      role: "user",
      seq: 7,
      text: "<dsh-note>hidden</dsh-note>\nHello",
      attachments: [
        { kind: "file", attachmentId: "opaque", name: "notes.md" },
        { kind: "image", attachmentId: "opaque", name: "/home/other/original.png" },
      ],
    },
  ])
  expect(text).toContain("Hello\nnotes.md\n[图片]")
  expect(text).not.toMatch(/hidden|opaque|original/)
})

it("鸿蒙只提供本机文本和回放文件，核对之前不可保存", () => {
  vi.stubEnv("MODE", "ohos")
  const show = vi.spyOn(HTMLDialogElement.prototype, "showModal").mockImplementation(function (this: HTMLDialogElement) {
    this.open = true
  })
  try {
    reviewExport("本机", [{ role: "user", text: "复核", seq: 1 }], false)
    const dialog = document.querySelectorAll<HTMLDialogElement>("dialog.export-dialog")
    const current = dialog[dialog.length - 1]
    expect([...current.querySelectorAll("option")].map(item => item.value)).toEqual(["text", "replay"])
    expect(current.querySelector<HTMLButtonElement>("button.primary")!.disabled).toBe(true)
    current.remove()
  } finally {
    show.mockRestore()
    vi.unstubAllEnvs()
  }
})
