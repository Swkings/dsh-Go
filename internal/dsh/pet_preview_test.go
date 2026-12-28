package dsh

import (
	"strings"
	"testing"
)

func TestPetPreviewProse(t *testing.T) {
	for _, tc := range []struct{ name, text, want string }{
		{"empty", " \t\r\n", ""},
		{"paragraphs", "  ## **天气**\r\n> - 明天\t__多云__\n1. 记得 *带伞* ☔", "天气 明天 多云 记得 带伞 ☔"},
		{"emphasis", "_Ready_ for ~~today~~ tomorrow!", "Ready for today tomorrow!"},
		{"ordinary", "A/B 对照结果是 1/2，3 < 5，明早 9:30 再看。", "A/B 对照结果是 1/2，3 < 5，明早 9:30 再看。"},
		{"options", "请选择是/否或开/关。", "请选择是/否或开/关。"},
		{"technical prose", "API key 和 cookie 都需要妥善保管。", "API key 和 cookie 都需要妥善保管。"},
		{"notes", "<dsh-note>one<\\/dsh-note>two\nthree</dsh-note>\n正文<!--internal-->。", "正文。"},
		{"incomplete note", "正文<dsh-note>omitted", "正文"},
		{"thought", "<think>omitted</think>\n正文", "正文"},
		{"link", "见[使用说明](https://example.invalid/a(b)/c)和[文档][id]。\n[id]: https://example.invalid/", "见使用说明和文档。"},
		{"image", "![omitted](file:///tmp/synthetic)\n已完成。", "已完成。"},
		{"table", "结果\n| A | B |\n|---|---|\n| 1 | 2 |\n---\n完成", "结果 完成"},
		{"inline code", "打开 `omitted` 或 ``a ` b`` 后即可。", "打开 或 后即可。"},
		{"incomplete span", "说明 `omitted\nmore", "说明"},
		{"fenced code", "完成。\n```go\nfunc example() {}\n```\n请查收。", "完成。 请查收。"},
		{"quoted plugin", "> ~~~dsh-ui\n> {\"type\":\"metric\"}\n> ~~~\n完成", "完成"},
		{"compact quote", ">~~~plugin\n>omitted\n>~~~\n完成", "完成"},
		{"indented code", "结果\n\n    print('omitted')\n\n完成", "结果 完成"},
		{"fence content", "~~~plugin\n- ~~~\nomitted\n~~~\n完成", "完成"},
		{"long fence", "开始\n````dsh-app\n```\nomitted\n````\n结束", "开始 结束"},
		{"incomplete fence", "开始\n~~~plugin\nomitted\n```\nmore", "开始"},
		{"plugin only", "```dsh-app\nomitted\n```", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := PetPreview(tc.text); got != tc.want {
				t.Errorf("unexpected public preview, got %d bytes, want %d", len(got), len(tc.want))
			}
		})
	}
}

func TestPetPreviewPrivate(t *testing.T) {
	for name, text := range map[string]string{
		"authorization":   "Authorization: Bearer placeholder",
		"cookie":          "Set-Cookie: sid=placeholder; Path=/",
		"assignment":      "**api_key** = synthetic",
		"localized":       "密钥：placeholder",
		"localized field": "API_KEY：placeholder",
		"formatting":      "sk-" + strings.Repeat("1", 9) + "__" + strings.Repeat("2", 9),
		"private key":     "-----BEGIN PRIVATE KEY-----\nexample",
		"split":           strings.Repeat("a", 115) + "sk-" + strings.Repeat("1", 30),
		"after cut":       strings.Repeat("a", 150) + " token=synthetic",
		"pair link":       "dshgo://pair?dummy",
		"link label":      "[password=synthetic](https://example.invalid)",
		"absolute":        "位于 /tmp/demo.txt",
		"adjacent":        "位于/data/示例",
		"windows":         `位于 C:\Users\Example\demo.txt`,
		"unc":             `位于 \\example\demo`,
		"relative":        "位于 ../demo",
		"workspace":       "位于 src/demo.go",
		"raw widget":      `{"type":"metric","value":"omitted"}`,
		"raw html":        "<script>omitted</script>",
		"direction":       "hello\u202e world",
	} {
		t.Run(name, func(t *testing.T) {
			if PetPreview(text) != "" {
				t.Error("private material reached the overlay")
			}
		})
	}
}

func TestPetPreviewCodePoints(t *testing.T) {
	prefix := strings.Repeat("🐾", 119)
	if PetPreview(prefix+"字") != prefix+"字" {
		t.Error("shortened a 120-code-point answer")
	}
	for _, suffix := range []string{"🌞!", strings.Repeat("字", 3000)} {
		if PetPreview(prefix+suffix) != prefix+"…" {
			t.Error("long answer must retain exactly 119 code points and an ellipsis")
		}
	}
}
