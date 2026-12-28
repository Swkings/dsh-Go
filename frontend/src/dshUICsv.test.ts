// @vitest-environment jsdom
import { afterEach, beforeEach, expect, it, vi } from "vitest"
import { assistantMarkdown } from "./dshUI"

vi.mock("./api", () => ({ api: {} }))
vi.mock("../bindings/github.com/Swkings/dsh-Go/internal/desktop/service", () => ({}))

const writeText = vi.fn(async (_: string) => {})
beforeEach(() => {
  document.body.innerHTML = '<div id="notice"></div>'
  vi.stubGlobal("navigator", { clipboard: { writeText } })
})
afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
  document.body.replaceChildren()
})

function draw(spec: object) {
  const view = assistantMarkdown("~~~dsh-ui\n" + JSON.stringify(spec) + "\n~~~")
  document.body.append(view)
  return view
}

async function expand(chart: object) {
  const view = draw({ type: "chart", ...chart })
  expect(view.querySelector(".dsh-ui-csv")).toBeNull()
  const details = view.querySelector<HTMLDetailsElement>(".dsh-ui-chart-data")!
  const opened = new Promise(resolve => details.addEventListener("toggle", resolve, { once: true }))
  details.open = true
  await opened
  expect(writeText).not.toHaveBeenCalled()
  return details
}

const copy = (parent: Element) => parent.querySelector<HTMLButtonElement>(".dsh-ui-csv button")!.click()

it("quotes CSV and marks formula-like text without changing signed numbers or the original table", async () => {
  const view = draw({
    type: "table",
    columns: ["=cmd", "b"],
    rows: [
      ["=1+1", "-12.5"],
      ["+SUM(A1:A2)", "+3"],
      ["@x", "-1,200"],
      ["-2+3", "-8%"],
      ["\tx", "-e5"],
      ["\rx", "-"],
      ['水电, "网"', 12345.6789],
      ["a\nb"],
    ],
  })
  expect(writeText).not.toHaveBeenCalled()
  expect(view.querySelector("td")?.textContent).toBe("=1+1")
  copy(view)
  expect(writeText).toHaveBeenCalledWith(
    '\'=cmd,b\n\'=1+1,-12.5\n\'+SUM(A1:A2),+3\n\'@x,"-1,200"\n\'-2+3,-8%\n\'\tx,\'-e5\n"\'\rx",\'-\n"水电, ""网""",12345.6789\n"a\nb",',
  )
  await vi.waitFor(() => expect(document.querySelector("#notice")?.textContent).toBe("已复制"))
})

it("copies the unstacked original series without suffixes, subtotal or placeholder dashes", async () => {
  const panel = await expand({
    kind: "stackedBar",
    categories: ["@A", "B"],
    series: [
      { name: "=C", values: [1200, 1350.5] },
      [300, null],
      { name: "ratio", kind: "line", axis: "right", values: [2, 3.05555] },
    ],
  })
  expect(panel.textContent).toContain("合计")
  expect(panel.textContent).toContain("右轴")
  copy(panel)
  expect(writeText).toHaveBeenCalledWith(",'=C,第 2 组,ratio\n'@A,1200,300,2\nB,1350.5,,3.05555")
})
it("copies heatmap labels and nulls from the grid", async () => {
  copy(
    await expand({
      kind: "heatmap",
      x: ["一", "二"],
      y: ["上午", "下午"],
      values: [
        [1, null],
        [2.5, 4],
      ],
    }),
  )
  expect(writeText).toHaveBeenCalledWith(",一,二\n上午,1,\n下午,2.5,4")
})
it("copies radar categories in source order", async () => {
  copy(await expand({ kind: "radar", categories: ["x", "y", "z"], values: [4, 3, 2] }))
  expect(writeText).toHaveBeenCalledWith(",第 1 组\nx,4\ny,3\nz,2")
})
it("offers no CSV for a gauge", async () => {
  expect((await expand({ kind: "gauge", value: 40 })).querySelector(".dsh-ui-csv")).toBeNull()
})

it("offers the same masked text for manual selection on denial", async () => {
  const view = draw({ type: "table", columns: ["A"], rows: [["password=" + "example"]] })
  writeText.mockRejectedValueOnce(new Error("denied"))
  copy(view)
  await vi.waitFor(() => expect(view.querySelector("textarea")).not.toBeNull())
  const area = view.querySelector("textarea")!
  expect(area.readOnly).toBe(true)
  expect(area.value).toBe("A\npassword=••••••")
  expect(writeText).toHaveBeenCalledWith(area.value)
  expect(area.selectionEnd).toBe(area.value.length)
  copy(view)
  await vi.waitFor(() => expect(view.querySelector("textarea")).toBeNull())
})
