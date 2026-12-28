package privacy

import (
	"strings"
	"testing"
)

func TestSensitive(t *testing.T) {
	for i, value := range []string{"密码：", "Cookie: ", "dshgo://pair?", "sk-" + strings.Repeat("x", 22), "API key="} {
		if !Sensitive("paragraph\n"+value) || !UnsafeLabel(value) {
			t.Errorf("missed protected text %d", i)
		}
	}
	for _, value := range []string{"two\nlines", "••••••", "a\u202eb"} {
		if Sensitive(value) || !UnsafeLabel(value) {
			t.Error("ambiguous label classified as credential")
		}
	}
	if UnsafeLabel("计划 · April") {
		t.Error("ordinary label hidden")
	}
}
