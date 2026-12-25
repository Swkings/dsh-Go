package tavern

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func schemaIssues(t *testing.T, schema, value any, want ...string) {
	t.Helper()
	got := validateStoryState(storyObject{"schema": schema}, value, true)
	var codes []string
	for _, item := range got {
		entry := item.(storyObject)
		code := entry["code"].(string)
		if path, ok := entry["path"].(string); ok {
			code += path
		}
		codes = append(codes, code)
	}
	if !slices.Equal(codes, want) || len(want) == 0 && got != nil {
		t.Fatalf("got %v; want %v", got, want)
	}
}

func TestStorySchemaAbsentNullAndNoDefaultsOrDerivation(t *testing.T) {
	def := storyObject{"schema": storyObject{"type": "null", "default": nil}, "init": nil}
	if got := validateStoryState(def, nil, false); !reflect.DeepEqual(got, []any{storyIssue("value_missing", "", "The state value is missing.")}) {
		t.Fatal(got)
	}
	if got := validateStoryState(def, nil, true); got != nil {
		t.Fatal(got)
	}
	value := storyObject{"score": 4}
	schema := storyObject{"required": []any{"name"}, "properties": storyObject{
		"name":  storyObject{"default": "keeper"},
		"score": storyObject{"type": "number", "x-dsh-step": 0, "x-dsh-derive": storyObject{"/": []any{1, 0}}},
	}}
	schemaIssues(t, schema, value, "value_required/name")
	if len(value) != 1 || value["score"] != 4 {
		t.Fatal("modified existing state")
	}
	schemaIssues(t, schema, storyObject{"score": math.Inf(1)}, "value_json")
}

func TestStorySchemaValueConstraintsAndPointers(t *testing.T) {
	schema := storyObject{"additionalProperties": false, "required": []any{"a/b~c"}, "properties": storyObject{
		"a/b~c": storyObject{"type": []any{"integer", "null"}, "enum": []any{nil, 3}},
		"bag":   storyObject{"items": storyObject{"type": "boolean"}, "minItems": 1, "maxItems": 2.0},
		"text":  storyObject{"type": "string", "properties": storyObject{}, "minLength": 1.0, "maxLength": json.Number("1")},
	}}
	schemaIssues(t, schema, storyObject{"a/b~c": nil, "bag": []any{true}, "text": "🐋"})
	schemaIssues(t, schema, storyObject{"a/b~c": 3.0})
	schemaIssues(t, schema, storyObject{"a/b~c": 2, "bag": []any{1, false, true}, "text": "🐋!", "x~/": false},
		"value_enum/a~1b~0c", "value_max_items/bag", "value_type/bag/0", "value_max_length/text", "value_additional/x~0~1")
	schemaIssues(t, schema, storyObject{"bag": []any{}, "text": ""}, "value_required/a~1b~0c", "value_min_items/bag", "value_min_length/text")
	schemaIssues(t, schema, storyObject{"a/b~c": 1.5, "bag": storyObject{}, "text": storyObject{}},
		"value_type/a~1b~0c", "value_type/bag", "value_type/text")
	schemaIssues(t, schema, []any{}, "value_type")
}

func TestStorySchemaBlockedChildrenAndUnsupportedRoot(t *testing.T) {
	fields := storyObject{
		"hidden":        storyObject{"type": "integer", "x-dsh-hidden": true, "x-dsh-by": []any{}},
		"unwritable":    storyObject{"type": "integer", "pattern": "^a"},
		"invalid":       storyObject{"type": "integer", "minimum": 0.2, "maximum": 0.8},
		"invalid-actor": storyObject{"type": "number", "x-dsh-by": "user"},
		"unknown":       storyObject{"type": "boolean", "x-vendor": "ignored"},
		"derived":       storyObject{"type": "string", "x-dsh-derive": storyObject{"unknown": 1}},
	}
	schemaIssues(t, storyObject{"properties": fields}, storyObject{"hidden": false, "unwritable": "a", "invalid": 1, "invalid-actor": false, "unknown": "no", "derived": 7}, "value_type/hidden", "value_type/unknown")
	got := validateStoryState(storyObject{"schema": fields["unwritable"]}, false, true)
	if !reflect.DeepEqual(got, []any{
		storyObject{"kind": "unsupported", "code": "schema_unsupported", "path": "/schema/pattern", "message": "Constraint is preserved but not executed; this subtree is not writable."},
		storyObject{"kind": "director", "code": "story_state_definition_unavailable"},
	}) {
		t.Fatal(got)
	}
	schemaIssues(t, fields["derived"], 1, "logic_operator/schema/x-dsh-derive", "story_state_definition_unavailable")
	schemaIssues(t, nil, nil, "schema_shape/schema", "story_state_definition_unavailable")
}

func TestStorySchemaExactMixedNumbersAndEnum(t *testing.T) {
	large := json.Number("9007199254740993")
	rounded := float64(9007199254740992)
	schemaIssues(t, storyObject{"type": "integer", "minimum": large}, rounded, "value_minimum")
	schemaIssues(t, storyObject{"type": "number", "maximum": rounded}, large, "value_maximum")
	schemaIssues(t, storyObject{"exclusiveMinimum": large}, large, "value_exclusive_minimum")
	schemaIssues(t, storyObject{"exclusiveMaximum": 0}, math.Copysign(0, -1), "value_exclusive_maximum")
	schemaIssues(t, storyObject{"type": "integer"}, json.Number("-2.0"))
	schemaIssues(t, storyObject{"type": "integer"}, json.Number("1.01"), "value_type")
	schemaIssues(t, storyObject{"type": "integer", "minimum": 0.2, "maximum": 0.8}, 0, "schema_definition/schema/minimum", "story_state_definition_unavailable")
	schemaIssues(t, storyObject{"type": "integer", "exclusiveMinimum": -2, "maximum": -0.7}, -1)
	schemaIssues(t, storyObject{"type": "integer", "exclusiveMinimum": json.Number("9223372036854775808"), "exclusiveMaximum": math.Nextafter(0x1p63, math.Inf(1))}, 1, "schema_definition/schema/minimum", "story_state_definition_unavailable")
	schemaIssues(t, storyObject{"type": "number", "exclusiveMinimum": 1.0}, math.Nextafter(1.0, 2.0))
	enum := storyObject{"enum": []any{storyObject{"x": []any{large, nil}}, storyObject{"x": []any{rounded, nil}}}}
	schemaIssues(t, enum, storyObject{"x": []any{int64(9007199254740993), nil}})
	schemaIssues(t, enum, storyObject{"y": []any{large, nil}}, "value_enum")
	schemaIssues(t, storyObject{"enum": []any{storyObject{"x": []any{0}}, storyObject{"x": []any{math.Copysign(0, -1)}}}}, nil, "schema_definition/schema/enum", "story_state_definition_unavailable")
}

func TestStorySchemaDeclarationLimits(t *testing.T) {
	nested := storyObject{}
	for range 64 {
		nested = storyObject{"items": nested}
	}
	schemaIssues(t, nested, []any{})
	schemaIssues(t, storyObject{"items": nested}, []any{}, "schema_limit/schema"+strings.Repeat("/items", 65), "story_state_definition_unavailable")
	fields := storyObject{}
	for i := range 2047 {
		fields[fmt.Sprintf("n%04d", i)] = storyObject{}
	}
	schema := storyObject{"properties": fields}
	schemaIssues(t, schema, storyObject{})
	fields["z"] = storyObject{}
	schemaIssues(t, schema, storyObject{}, "schema_limit/schema/properties/z", "story_state_definition_unavailable")
}
