// @vitest-environment jsdom
import { describe, expect, it } from "vitest"
import { streamMarkdown } from "./streamMarkdown"
import { markdown } from "./ui"

function draft(text: string, body = document.createElement("div")) {
  streamMarkdown(body, text, true)
  return body
}

describe("流式 Markdown 尾段", () => {
  it("闭合嵌套强调，暂缓空标记，保留字面量和已经完成的格式", () => {
    expect(draft("**粗 *斜").querySelector("strong em")?.textContent).toBe("斜")
    expect(draft("*斜 **粗").querySelector("em strong")?.textContent).toBe("粗")
    expect(draft("这是 **").textContent?.trim()).toBe("这是")
    expect(draft("**a *").querySelector("strong")?.textContent).toBe("a")
    expect(draft("**粗体** 然后 *").textContent?.trim()).toBe("粗体 然后")
    expect(draft("> first\n> **尾段").querySelector("blockquote strong")?.textContent).toBe("尾段")
    expect(draft("- 内容\n- ~~删除").querySelector("li del")?.textContent).toBe("删除")
    expect(draft("call my_func_name now, 2 * 3 = 6, \\*literal").textContent?.trim()).toBe(
      "call my_func_name now, 2 * 3 = 6, *literal",
    )
    expect(draft("**旧段\n\n新段落").querySelector("strong")).toBeNull()
    expect(draft("设 \\(a_1 * b_2\\) 和 **粗").querySelector("strong")?.textContent).toBe("粗")
  })

  it("残缺目标跨入上一段、网址标签和嵌套标记时仍然不可见", () => {
    const body = draft("见[资料](https://example.org/hidden")
    draft("见[资料](https://example.org/hidden\n\n后文", body)
    expect(body.firstElementChild?.textContent).toBe("见资料")
    const first = body.firstElementChild
    draft("见[资料](https://example.org/hidden\n\n后文 **继续", body)
    expect(body.firstElementChild).toBe(first)
    expect(body.querySelector("strong")?.textContent).toBe("继续")
    for (const text of [
      "[https://example.org](https://example.org/hidden",
      "**[资料](hidden**",
      "见[资料](hidden\\)",
      '见[资料](<hidden> "说明',
      "见[资料](hidden\n",
      "见[资料](hidden\n# 另一段",
      "见[资料](hidden\n\n[引用][id]\n\n[id]: https://example.org",
      "见[资料](hidden-long-target\n\n[资料](hidden\n\n**继续",
      "| 列名 |\n|---|\n| [资料](hidden |",
    ]) {
      draft(text, body)
      expect(body.innerHTML).not.toContain("hidden")
      expect(body.querySelector("a,img,[href],[src]")).toBeNull()
    }
  })

  it("前一项的残缺链接不会在新列表项或新单元格出现时重新露出目标", () => {
    const head = "## 标题\n\n"
    const broken = "[文档](https://example.org/hidden"
    const ready = "[说明](https://example.org/ready)"
    for (const prefix of ["- ", "> 1. "]) {
      const body = draft(head + prefix + broken)
      const frozen = body.firstChild
      const list = head + prefix + broken + "\n" + prefix + ready + "\n" + prefix + "**继续"
      draft(list, body)
      expect(body.firstChild).toBe(frozen)
      expect(body.innerHTML).not.toContain("hidden")
      expect(body.querySelector("li")?.textContent).toBe("文档")
      expect(body.querySelector("li .link-text")?.textContent).toContain("ready")
      expect(body.querySelector("li strong")?.textContent).toBe("继续")
      expect(draft(list + "**\n\n后文", body).innerHTML).not.toContain("hidden")
    }
    const nested = draft("- " + broken + "\n  - 子项")
    expect(nested.innerHTML).not.toContain("hidden")
    expect(nested.querySelector("li li")?.textContent).toBe("子项")
    const literal = draft("- `" + broken + "`\n- " + broken + "\n- 末项")
    expect(literal.querySelector("code")?.textContent).toBe(broken)
    expect(literal.querySelector("li:nth-child(2)")?.textContent).toBe("文档")
    const table = head + "| 第一列 | 第二列 |\n|---|---|\n| " + broken
    const body = draft(table)
    const frozen = body.firstChild
    for (const tail of ["", " | " + ready, " | " + ready + " |\n| a\\|b | **继续"]) {
      draft(table + tail, body)
      expect(body.firstChild).toBe(frozen)
      expect(body.innerHTML).not.toContain("hidden")
      expect(body.querySelector("td")?.textContent).toBe("文档")
      if (tail) expect(body.querySelector("td .link-text")?.textContent).toContain("ready")
    }
    expect(body.querySelector("td strong")?.textContent).toBe("继续")
    expect(body.textContent).toContain("a|b")
    const escaped = draft("| 第一列 | 第二列 |\n|---|---|\n| a\\|b " + broken)
    expect(escaped.querySelector("td")?.textContent).toBe("a|b 文档")
  })

  it("含反引号、引用和 CRLF 的逐字流与直接渲染相同", () => {
    const body = draft("")
    for (const sample of [
      "> 第一段\n> **后文\n\n见[文档](https://example.org)",
      "````js\r\n```\r\n\r\n**字面量\r\n````\r\n\r\n**下一段",
      "段落\n\n| 模型 | 价格 |\n|---|---|\n| V4 | 4",
    ]) {
      for (let i = 1; i <= sample.length; i++) {
        const text = sample.slice(0, i)
        expect(draft(text, body).innerHTML).toBe(draft(text).innerHTML)
      }
    }
  })

  it("反引号内的标记、链接和围栏内的代码都是字面量", () => {
    expect(draft("运行 `").textContent?.trim()).toBe("运行")
    const code = "a **b** [文档](url"
    expect(draft("执行 `" + code).querySelector("code")?.textContent).toBe(code)
    expect(draft("执行 ``a `b").querySelector("code")?.textContent).toBe("a `b")
    expect(draft("执行 `a` and `b").querySelector("code:last-child")?.textContent).toBe("b")
    expect(draft("段落\n\n```pyth").querySelector("pre")).toBeNull()
    for (const prefix of ["~~~~text\n", "> ```js\n> ", "- ```js\n  ", "    "]) {
      expect(
        draft(prefix + code)
          .querySelector("pre code")
          ?.textContent?.trim(),
      ).toBe(code)
    }
  })

  it("链接目标逐字到达时只显示标签，图片等到完整才显示", () => {
    const body = draft("## 标题\n\n")
    const heading = body.querySelector("h2")
    const target = "https://example.org/hidden_(preview)?x=123"
    for (let i = 0; i <= target.length; i++) {
      draft("## 标题\n\n见[文档](" + target.slice(0, i), body)
      expect(body.querySelector("h2")).toBe(heading)
      expect(body.querySelector("p")?.textContent).toBe("见文档")
      expect(body.querySelector("a,img,[href],[src]")).toBeNull()
    }
    for (const tail of ["![示意", "![示意]", "![示意](" + target, "<b"]) {
      expect(draft("图：" + tail).textContent?.trim()).toBe("图：")
    }
    for (const prefix of ["- ", "> ", "| 项目 |\n|---|\n| "]) {
      const body = draft(prefix + "[说明](" + target)
      expect(body.textContent).toContain("说明")
      expect(body.innerHTML).not.toContain("hidden")
    }
    const ready = "见[文档](" + target + ")，![图](https://example.org/ready)"
    expect(draft(ready).innerHTML).toBe(markdown(ready).innerHTML)
    expect(draft("[1] 引用").textContent?.trim()).toBe("[1] 引用")
  })

  it("等待表格分隔行和结构起始标记，接受截断及改写", () => {
    const body = draft("前文")
    for (const tail of [
      "\n\n#",
      "\n\n- ",
      "\n==",
      "\n\n| 模型 | 价格 |",
      "\n\n| 模型 | 价格 |\n|---|",
      "\n| 模型 | 价格 |\n",
    ]) {
      expect(draft("前文" + tail, body).innerHTML).toBe(markdown("前文").innerHTML)
    }
    const table = "| 模型 | 价格 |\n|---|---|\n| V4 | 4"
    expect(draft(table, body).querySelector("td:last-child")?.textContent).toBe("4")
    expect(draft("改写为 **正文", body).querySelector("strong")?.textContent).toBe("正文")
    expect(draft("", body).textContent).toBe("")
  })
})
