package scriptvm

import (
	"reflect"
	"testing"
)

func TestVariableMerge(t *testing.T) {
	got, err := Run(t.Context(), Input{Content: `
		await replaceVariables({bag:{kept:null,score:0,old:true}, items:[1,2], off:false})
		const fields = {bag:{kept:1,score:4,new:"茶"}, items:[3], off:1, options:[{color:"blue"}]}
		const pending = TavernHelper.insertVariables(fields,{type:"chat"})
		fields.options[0].color = "red"
		const seen = getVariables()
		if (seen.bag.kept !== null || seen.bag.score || seen.off || seen.bag.new !== "茶" ||
			seen.items.length !== 2 || seen.options[0].color !== "blue") throw Error()
		const first = await pending
		first.options[0].color = "returned"
		const saved = await insertOrAssignVariables({bag:{score:7},items:[9],nan:NaN,missing:undefined})
		if (saved.items.length !== 1 || !saved.bag.old || saved.bag.score !== 7 ||
			saved.nan !== null || "missing" in saved || saved.options[0].color !== "blue") throw Error()
		saved.bag.score = 8
	`})
	bag, _ := got.Variables["bag"].(map[string]any)
	if err != nil || bag["score"] != float64(7) {
		t.Fatal("merge overwrote retained fields or exposed live state", err)
	}
}

func TestVariableDelete(t *testing.T) {
	got, err := Run(t.Context(), Input{Content: `
		await insertOrAssignVariables({items:[{k:1},{k:null},3], value:0})
		const a = await deleteVariable("items[1].k", {type:"chat"})
		if (!a.delete_occurred || "k" in a.variables.items[1]) throw Error()
		const b = await TavernHelper.deleteVariable("items[0]")
		if (!b.delete_occurred || b.variables.items.length !== 2) throw Error()
		b.variables.items.pop()
		for (const path of ["items[3]","items[1].k","value.a","missing","toString"]) {
			const x = await deleteVariable(path)
			if (x.delete_occurred || x.variables.items.length !== 2) throw Error()
		}
	`})
	want := []any{map[string]any{}, float64(3)}
	if err != nil || !reflect.DeepEqual(got.Variables["items"], want) {
		t.Fatal("delete path or returned snapshot", err)
	}
}

func TestVariableOwnKeys(t *testing.T) {
	got, err := Run(t.Context(), Input{Content: `
		await insertVariables(JSON.parse('{"__proto__":{"local":1},"constructor":{"keep":1}}'))
		await insertOrAssignVariables(JSON.parse('{"__proto__":{"new":2},"constructor":{"new":2}}'))
		if (({}).local || ({}).new || getVariables().constructor.keep !== 1) throw Error()
		const result = await deleteVariable("__proto__.local")
		if (!result.delete_occurred || ({}).new) throw Error()
	`})
	if err != nil || !reflect.DeepEqual(got.Variables["__proto__"], map[string]any{"new": float64(2)}) {
		t.Fatal("own JSON keys", err)
	}
}

func TestVariableFailureInEvent(t *testing.T) {
	for name, code := range map[string]string{
		"global":  `insertVariables({x:1}, {type:"global"})`,
		"message": `insertOrAssignVariables({x:1}, {type:"message"})`,
		"script":  `deleteVariable("x", {type:"script"})`,
		"empty":   `deleteVariable("")`,
		"invalid": `insertOrAssignVariables({x:Symbol()})`,
		"updater": `updateVariablesWith(async () => {await Promise.resolve();throw Error("private")})`,
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Run(t.Context(), Input{Content: `
				await replaceVariables({x:2})
				eventOn("change", () => { ` + code + ` })
				await eventEmit("change")
			`})
			if err != errFailed || !reflect.DeepEqual(got, Result{}) {
				t.Fatal("unawaited variable failure was committed", err)
			}
		})
	}
}
