// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest"
import { assistantMarkdown } from "./dshUI"
import { applyLanguage, languages, tr } from "./i18n"

const draw = (json: unknown) => assistantMarkdown("~~~dsh-ui\n" + JSON.stringify(json) + "\n~~~")
function show(json: unknown) {
  const cards = draw(json)
  const card = cards.querySelector<HTMLElement>(".dsh-ui-dialect")
  expect(card).not.toBeNull()
  card!.querySelector(".dsh-ui-source")!.remove()
  return card!
}
const values = (view: Element, selector: string) =>
  Array.from(view.querySelectorAll(selector), el => el.textContent)
const pixel =
  "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

afterEach(async () => {
  vi.unstubAllGlobals()
  await applyLanguage("zh")
})

// dsh_ui_dialect_genui_test.dart: status report, tables, charts and sections.
it("preserves a genui report, folding runs of host actions into a single inert note", () => {
  const view = show({
    title: "本周构建",
    items: [
      {
        type: "grid",
        cols: 3,
        items: [
          { type: "stat", label: "通过", value: "26", delta: "+4" },
          { type: "stat", label: "失败", value: "2", delta: "-1" },
          { type: "stat", label: "耗时", value: "6.2 分" },
        ],
      },
      {
        type: "table",
        columns: ["任务", "状态", "耗时"],
        types: ["text", "badge", "num"],
        rows: [
          ["lint", "通过", 42],
          ["test", "失败", 318],
        ],
      },
      {
        type: "steps",
        current: 1,
        steps: [{ title: "拉代码" }, { title: "跑测试", desc: "第 2 个分片失败" }, { title: "发布" }],
      },
      {
        type: "callout",
        tone: "warning",
        title: "注意",
        content: "\x60test\x60 的 [日志](https://ci.example/1) 里有 ==超时==",
      },
      { type: "echart", preset: "bar" },
      { type: "button", label: "重跑", action: "rerun" },
      { type: "submit", label: "提交", action: "grade" },
    ],
  })
  expect(view.querySelector(".dsh-ui-title")?.textContent).toBe("本周构建")
  expect(values(view, ".dsh-ui-row .dsh-ui-metric strong")).toEqual(["26", "2", "6.2 分"])
  expect(view.querySelector("strong[data-tone=bad]")?.textContent).toBe("2")
  expect(values(view, "th")).toEqual(["任务", "状态", "耗时"])
  expect(values(view, ".dsh-ui-steps li > span")).toEqual(["已完成", "进行中", "待开始"])
  expect(view.querySelector(".dsh-ui-steps small")?.textContent).toBe("第 2 个分片失败")
  expect(view.querySelector(".dsh-ui-panel")?.textContent).toBe("注意test 的 日志 里有 超时")
  expect(values(view, ".dsh-ui-web")).toEqual(["图表 · 在网页版查看", "可交互内容 · 在网页版查看"])
  expect(view.textContent).not.toMatch(/重跑|提交|ci\.example/)
  expect(view.querySelector("a,form,input,script,.dsh-ui-reply")).toBeNull()
})

it("joins series by first-seen labels with gaps and keeps the chart data and CSV views", async () => {
  const view = show({
    items: [
      {
        type: "chart",
        kind: "bars",
        horizontal: true,
        series: [
          {
            label: "今年",
            data: [
              { label: "Q1", value: 30 },
              { label: "Q2", value: 45 },
            ],
          },
          {
            label: "去年",
            data: [
              { label: "Q2", value: 20 },
              { label: "Q2", value: 999 },
            ],
          },
        ],
      },
    ],
  })
  expect(view.querySelector(".dsh-ui-chart")?.getAttribute("data-kind")).toBe("hbar")
  const details = view.querySelector<HTMLDetailsElement>(".dsh-ui-chart-data")!
  details.open = true
  details.dispatchEvent(new Event("toggle"))
  expect(values(details, "tbody th")).toEqual(["Q1", "Q2"])
  expect(values(details, "td")).toEqual(["30", "—", "45", "20"])
  expect(details.querySelector(".dsh-ui-csv")).not.toBeNull()
  expect(
    show({
      type: "chart",
      kind: "line",
      data: [
        { label: "A", value: 4 },
        { label: "B", value: 5 },
      ],
    }).querySelector("[data-kind=line]"),
  ).not.toBeNull()
  expect(
    show({ items: [{ type: "chart", data: [{ label: "A", value: "missing" }] }] }).querySelector(".dsh-ui-web"),
  ).not.toBeNull()
})

it("maps rich headings, weighted columns, list aliases, sections and static code without a reply path", () => {
  const view = show([
    {
      type: "card",
      title: "发布",
      eyebrow: "周报",
      accent: "#2396aa",
      items: [
        {
          type: "row",
          items: [
            { type: "col", width: 25, items: [{ type: "badge", label: "运行中" }] },
            { type: "col", width: 75, items: [{ type: "text", size: "h1", center: true, content: "**进度**" }] },
          ],
        },
        { type: "keyvalue", pairs: [{ key: "版本", value: "0.2.1" }] },
        { type: "list", items: ["纯文字", { label: "标题", description: "说明" }, { body: "备注" }] },
        { type: "timeline", items: [{ title: "发布", time: "10-30", desc: "公测" }] },
        { type: "tabs", tabs: [{ label: "概览", items: [{ type: "text", content: "内容" }] }] },
        {
          type: "accordion",
          items: [{ title: "详情", items: [{ type: "code", lang: "ts", code: "const a = 1" }] }],
        },
        { type: "json", value: { ok: true } },
        { type: "diff", diffs: [{ path: "a.txt", oldText: "before", newText: "after" }] },
      ],
    },
  ])
  expect(Array.from(view.querySelectorAll<HTMLElement>(".dsh-ui-row > div"), n => n.style.flexGrow)).toEqual([
    "3",
    "9",
  ])
  const headline = view.querySelector<HTMLElement>(".dsh-ui-rich strong")!.parentElement!
  expect(headline.style.textAlign).toBe("center")
  expect(headline.style.fontSize).toBe("20px")
  expect(values(view, "dt,dd")).toEqual(["版本", "0.2.1"])
  expect(values(view, ".dsh-ui-list li")).toEqual(["纯文字", "标题说明", "备注"])
  expect(view.querySelector(".dsh-ui-timeline")?.textContent).toBe("10-30 · 发布公测")
  expect(values(view, "summary")).toEqual(["概览", "详情"])
  expect(values(view, "pre code")).toEqual(["const a = 1", '{\n  "ok": true\n}', "--- a.txt\n-before\n+after"])
})

it("limits spark history to 30 finite samples and maps ring percentages", () => {
  const view = show({
    items: [
      { type: "hero", title: "余额", value: 12, spark: Array.from({ length: 40 }, (_, i) => i) },
      { type: "stat", label: "坏的", value: "1", spark: [1, "bad"] },
      { type: "progress", variant: "ring", value: 40, label: "额度", valueLabel: "已完成 40%" },
    ],
  })
  expect(view.querySelectorAll(".dsh-ui-metric svg")).toHaveLength(1)
  expect(view.querySelector(".dsh-ui-metric path")?.getAttribute("d")?.match(/[ML]/g)).toHaveLength(30)
  expect(view.querySelector(".dsh-ui-progress-ring span")?.textContent).toBe("已完成 40%")
  expect(view.querySelector(".dsh-ui-progress-ring circle:last-child")?.getAttribute("stroke-dasharray")).toBe(
    "40 100",
  )
})

it("does not evaluate a binding, execute a program, render a live link or trigger remote media", () => {
  const fetch = vi.fn()
  vi.stubGlobal("fetch", fetch)
  const view = show({
    calc: { expr: "unknown()" },
    items: [
      { type: "text", content: "<img src=x onerror=run()>" },
      { type: "image", src: pixel, alt: "点" },
      { type: "image", src: "https://example.invalid/a.png" },
      { type: "image", src: "/mmx-files/a.png" },
      { type: "image", src: "data:image/png;base64," + btoa("<svg/>") },
      { type: "image", src: pixel.replace("png", "gif") },
      { type: "image", src: "data:image/png;base64," + btoa("\x89PNG\r\n\x1a\n\0\0\0\rIHDR\0\0\x10\0\0\0\x10\0") },
      {
        type: "image-group",
        items: [
          { src: pixel, caption: "一" },
          { src: "https://example.invalid/photo" },
          { src: pixel, alt: "二" },
        ],
      },
      { type: "link", label: "文字", href: "javascript:run()" },
      { type: "options", options: ["A", "B"] },
      { type: "confirm", label: "confirm" },
      { type: "form", children: [{ type: "number", bind: "x" }] },
      { type: "plot", fn: "x" },
      { type: "app", code: "run()" },
      { type: "quiz", options: ["A", "B"], answer: 1 },
      { type: "stat", label: "bad", value: { "=": "1+1" } },
      { type: "slider", bind: "x", onChange: "run()" },
    ],
  })
  expect(Array.from(view.querySelectorAll("img"), img => img.src)).toEqual([pixel, pixel, pixel])
  expect(view.querySelector(".dsh-ui-web")?.textContent).toBe("图片 · 在网页版查看")
  expect(view.querySelector("script,svg,iframe,a,input,form,button,[onclick],[onerror],[srcset]")).toBeNull()
  expect(fetch).not.toHaveBeenCalled()
})

it("keeps index columns, booleans, and long plugin reports within their independent 32 KiB budget", () => {
  const indexed = show({
    type: "table",
    columns: ["#", "ok", "text"],
    types: ["index"],
    rows: [
      [0, true, "[name](https://example.invalid)"],
      [0, false],
    ],
  })
  expect(values(indexed, "td")).toEqual(["1", "✓", "name", "2", "", ""])
  const report = {
    items: [
      {
        type: "table",
        columns: ["任务", "说明"],
        rows: Array.from({ length: 50 }, (_, i) => [i, "中".repeat(140)]),
      },
    ],
  }
  expect(show(report).querySelectorAll("tbody tr")).toHaveLength(50)
  for (const invalid of [
    { v: 2, ...report },
    { type: "metric", label: "高", value: 0, comment: "中".repeat(5500) },
    { ...report, payload: "中".repeat(5000) },
    { items: Array(33).fill("text") },
    { items: [{ type: "arrow" }, { type: "icon" }] },
    {
      items: [
        {
          type: "json",
          value: Array(68)
            .fill(0)
            .reduce(raw => [raw], []),
        },
      ],
    },
  ])
    expect(draw(invalid).querySelector(".dsh-ui-card")).toBeNull()
})

it("uses the translated web-only hint for each language", async () => {
  for (const language of Object.keys(languages)) {
    await applyLanguage(language)
    expect(show({ type: "button", label: "secret" }).textContent).toBe(tr("{0} · 在网页版查看", tr("可交互内容")))
  }
})
