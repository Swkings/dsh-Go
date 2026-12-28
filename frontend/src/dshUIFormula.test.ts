import { expect, it, vi } from "vitest"
import { compileFormula } from "./dshUIFormula"

// Mirrors the live-card tests in app/test/chat/dsh_ui/dsh_ui_live_test.dart.
it.each([
  ["2^3^2", 512],
  ["-2^2", -4],
  ["2^-2", 0.25],
  ["sqrt(16) + round(2.345, 2)", 6.35],
  ["sin(pi/2) + ln(e) + log(1000)", 5],
  ["min(4, 2, 8) + max(1, 3, 2)", 5],
  ["atan2(1, 1) * 4", Math.PI],
  ["3 >= 2", 1],
  ["3 == 2", 0],
  ["if(1 < 2, 5, sqrt(-1))", 5],
  ["if(0!=0,1,2)", 2],
  ["if(0, missing, .3e+2 / 3.)", 10],
  ["abs(-1)+clamp(10,2,4)+pow(3,2)+hypot(3,4)", 19],
  ["exp(0)+tan(0)+cos(pi)+asin(0)+acos(1)+atan(0)", 0],
  ["floor(1.9)+ceil(2.1)+sign(-2)+round(-2.5)", 0],
  ["-5%-3 + -5%3", 2],
])("evaluates %s with the live arithmetic rules", (source, expected) => {
  expect(compileFormula(source, null)?.()).toBeCloseTo(expected)
})

it("reads only own numeric fields of one JSON snapshot and supports a free plot x", () => {
  const data = { vip: true, k: 1, x: 2, unit_price: " -5e-1 ", rows: [{ n: 4 }] }
  expect(compileFormula("if(data.vip, 0.8, 1)", data)?.()).toBe(0.8)
  expect(compileFormula("unit_price * data.rows[000000].n", data)?.()).toBe(-2)
  expect(compileFormula("data[0]", ["2"])?.()).toBe(2)
  expect(compileFormula("data[0]", { 0: "3" })?.()).toBe(3)
  expect(compileFormula("x^2", data)?.(3)).toBe(4)
  const f = compileFormula("x^2+k", data, "x")!
  data.k = 100
  expect(f(3)).toBe(10)
  expect(f(-2)).toBe(5)
  const getter = vi.fn(() => 1)
  const source = Object.defineProperty(Object.create({ inherited: 1 }), "a", { get: getter })
  expect(compileFormula("data.a", source)?.()).toBeNull()
  expect(getter).not.toHaveBeenCalled()
  expect(compileFormula("inherited", source)?.()).toBeNull()
  expect(compileFormula("data.rows.length", data)?.()).toBeNull()
  for (const value of ["", "0x10", "1+1", "true", {}, [2], NaN])
    expect(compileFormula("n", { n: value })?.()).toBeNull()
})

it("keeps nonfinite subexpressions undefined even in comparisons, powers and conditions", () => {
  for (const source of [
    "1/0",
    "2%0",
    "sqrt(-1)",
    "exp(1000)>0",
    "(1/0)^0",
    "if(missing,1,2)",
    "clamp(1,2,0)",
    "round(1.3,-1)",
    "round(1.3,7)",
    "round(1,1.5)",
  ])
    expect(compileFormula(source, {})?.(), source).toBeNull()
})

it("does not admit JS syntax, property calls, unknown functions, chained comparisons or excess arguments", () => {
  for (const source of [
    "data.a = 1",
    "x++",
    "if(1,2)",
    "x<2<3",
    "1;2",
    "x||1",
    "2x",
    "1 2",
    "0x10",
    "1e999",
    "Math.sin(x)",
    "constructor()",
    "data.constructor.constructor(1)",
    "globalThis.alert(1)",
    "data[x]",
    "data['x']",
    "data.rows[1000000]",
    "data.x()",
    "data.a[0]()",
    "sin",
    "min(1)",
    "max(1,2,3,4,5,6,7,8,9)",
  ])
    expect(compileFormula(source, {}, "x"), source).toBeNull()
})

it("honors the source, token, expression/unary depth and path segment limits", () => {
  for (const [atLimit, beyond] of [
    ["1".padEnd(256), "1".padEnd(257)],
    ["+1".repeat(64), "+1".repeat(64) + "+1"],
    ["(".repeat(7) + "1" + ")".repeat(7), "(".repeat(8) + "1" + ")".repeat(8)],
    ["-".repeat(14) + "1", "-".repeat(15) + "1"],
    ["data" + ".a".repeat(16), "data" + ".a".repeat(17)],
  ]) {
    expect(compileFormula(atLimit, {})).not.toBeNull()
    expect(compileFormula(beyond, {})).toBeNull()
  }
})
