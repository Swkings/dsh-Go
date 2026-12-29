package share

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func profileCode(t *testing.T, raw string) string {
	t.Helper()
	code, err := encodeCode([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func TestProfileUserSettingsOnly(t *testing.T) {
	code := profileCode(t, `{
    "v":1,"kind":"profile","name":"private-field",
    "settings":{
      "ui-theme":{"preference":"light","fontSize":16,"textFontFamily":"private-field","codeFontSize":{"script":"private-field"},"apiKey":"private-field"},
      "ui-chat":{"linkOpening":"sidebar","transcriptView":"private-field","collapseTiming":["private-field"]},
      "ui-sidebar-documentpreview":{"newFilePreview":false},
      "locale":{"preference":"zh-CN"},
      "account":{"enabled":true},
      "permissions":{"allow":true},
      "plugin:sample":{"preference":"light"}
    },
    "plugins":[{"source":"private-field"}],"presets":[{}],"skills":[{}],"workshop":[{}],"agentsMd":"private-field"
  }`)
	want := []ProfileSetting{
		{"locale", "preference", "zh-CN"},
		{"ui-chat", "linkOpening", "sidebar"},
		{"ui-sidebar-documentpreview", "newFilePreview", false},
		{"ui-theme", "fontSize", float64(16)},
		{"ui-theme", "preference", "light"},
	}
	for _, in := range []string{" \t" + code + "\n", "\ufeff" + `{"dshgo":1,"kind":"conversation","code":"` + code + `","assets":{"private-field":{}}}`} {
		p, err := DecodeProfile([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(p.Settings(), want) || p.Skipped != 13 {
			t.Fatalf("unexpected filtered profile: %d fields and %d skipped", len(p.Settings()), p.Skipped)
		}
		p.Settings()[0].Value = "private-field"
		out, err := json.Marshal(p.Settings())
		if err != nil || bytes.Contains(out, []byte("private-field")) {
			t.Fatal("non-shareable fields survived or result mutable")
		}
	}
}

func TestProfileRejectInvalidBody(t *testing.T) {
	const valid = `{"v":1,"kind":"profile"}`
	code := profileCode(t, valid)
	for _, tc := range []struct {
		name, raw string
		want      error
	}{
		{"wrong-kind", profileCode(t, `{"v":1,"kind":"plugin"}`), wrongKind},
		{"new-version", profileCode(t, `{"v":2,"kind":"profile"}`), newer},
		{"missing-version", profileCode(t, `{"kind":"profile"}`), invalid},
		{"bad-header", `{"dshgo":"1","code":"` + code + `"}`, invalid},
		{"missing-header", `{"code":"` + code + `"}`, invalid},
		{"bad-field", profileCode(t, `{"kind":"profile","v":1,"settings":{"ui-theme":"dark"}}`), invalid},
		{"bad-namespace", profileCode(t, `{"kind":"profile","v":1,"settings":{"ui theme":{"fontSize":16}}}`), invalid},
		{"bad-section", profileCode(t, `{"kind":"profile","v":1,"settings":[]}`), invalid},
		{"bad-list", profileCode(t, `{"kind":"profile","v":1,"workshop":{}}`), invalid},
		{"many-skills", profileCode(t, `{"kind":"profile","v":1,"skills":[`+strings.Repeat("{},", 32)+"{}]}"), invalid},
		{"oversize-agents", profileCode(t, `{"kind":"profile","v":1,"agentsMd":"`+strings.Repeat("🐳", 32769)+`"}`), invalid},
		{"checksum", code[:len(code)-1] + "!", invalid},
		{"link", "https://example.invalid/#" + code, invalid},
		{"bad-utf8", "\xff" + code, invalid},
		{"encoded-limit", strings.Repeat("A", profileLimit+1), tooLarge},
		{"file-limit", strings.Repeat(" ", MaxProfileFileBytes) + code, tooLarge},
		{"inflated-limit", profileCode(t, valid+strings.Repeat(" ", profileLimit-len(valid)+1)), tooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := DecodeProfile([]byte(tc.raw))
			if p != nil || err != tc.want {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
		})
	}
	if _, err := DecodeProfile([]byte(profileCode(t, valid+strings.Repeat(" ", profileLimit-len(valid))))); err != nil {
		t.Fatal(err)
	}
}

func TestProfileWrongTypesNeverReachPreview(t *testing.T) {
	p, err := DecodeProfile([]byte(profileCode(t, `{
    "kind":"profile","v":1,
    "settings":{
      "ui-theme":{"fontSize":12.25,"terminalFontSize":-14,"codeFontSize":9007199254740992,"preference":false},
      "ui-chat":{"linkOpening":"file:/private"},
      "ui-sidebar-documentpreview":{"newFilePreview":1},
      "shortcuts":{"stopSequenceMs":"200"},
      "locale":{"preference":"private-field"}
    }
  }`)))
	if err != nil || len(p.Settings()) != 0 || p.Skipped != 8 {
		t.Fatalf("unsafe profile values: %v", err)
	}
}

func TestProfileExport(t *testing.T) {
	settings := []ProfileSetting{
		{"ui-sidebar-documentpreview", "newFilePreview", false},
		{"ui-theme", "fontSize", float64(16)},
		{"ui-theme", "preference", "dark"},
	}
	file, err := EncodeProfile(settings)
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		V    int `json:"dshgo"`
		Kind string
		Code string
	}
	if json.Unmarshal(file, &envelope) != nil || envelope.V != 1 || envelope.Kind != "profile" {
		t.Fatal("not a v1 profile file")
	}
	for _, source := range [][]byte{file, []byte(envelope.Code)} {
		p, err := DecodeProfile(source)
		if err != nil || !reflect.DeepEqual(p.Settings(), settings) || p.Skipped != 0 {
			t.Fatal("mismatched profile", err)
		}
	}
	for _, invalid := range [][]ProfileSetting{nil, {settings[0], settings[0]}, {{"ui-theme", "preference", "other"}}, {{"account", "preference", "dark"}}, {{"ui-theme", "fontSize", []any{12}}}} {
		if _, err := EncodeProfile(invalid); err != review {
			t.Fatal("expected review failure", err)
		}
	}
}

func TestDecodeDocument(t *testing.T) {
	// The untrusted envelope can label a profile "conversation". Only
	// the verified body decides what can reach the preview.
	const body = `{"v":1,"kind":"profile","plugins":[{"command":"hidden"}],"settings":{"account":{"name":"private"},"ui-theme":{"preference":"dark"}}}`
	envelope := func(code string) []byte {
		return []byte("\ufeff" + `{"dshgo":1,"kind":"conversation","code":"` + code + `"}`)
	}
	code := profileCode(t, body)
	replay, prefs, err := DecodeDocument(envelope(code))
	if err != nil || replay != nil || prefs.Skipped != 2 || !reflect.DeepEqual(prefs.Settings(), []ProfileSetting{{"ui-theme", "preference", "dark"}}) {
		t.Fatal("unexpected system-open projection", err)
	}
	for _, tc := range []struct {
		data []byte
		want error
	}{
		{[]byte(code), invalid},
		{envelope(code + "x"), invalid},
		{envelope(profileCode(t, `{"v":1,"kind":"unknown"}`)), wrongKind},
		{envelope(profileCode(t, `{"v":2,"kind":"profile"}`)), newer},
		{envelope(profileCode(t, `{"v":1,"kind":"profile","settings":"wrong"}`)), invalid},
		{envelope(profileCode(t, body+strings.Repeat(" ", profileLimit))), tooLarge},
	} {
		r, p, err := DecodeDocument(tc.data)
		if r != nil || p != nil || err != tc.want {
			t.Fatal("system open accepted an invalid file", err)
		}
	}
}
