package social

import (
	"bytes"
	"testing"
)

func TestPorchModelPrivacy(t *testing.T) {
	key := RandomID()
	for _, text := range []string{"密码：示例", "口令=例", "手机号码：示例", "密钥:示例", key} {
		if _, err := modelInput(args{"name": text}, key); err != errPrivate {
			t.Fatal("private prompt reached model")
		}
	}
	input, err := modelInput(args{"lines": []line{{"guest", "请看 https://example.org/path，电话０１２３４５６７。"}}}, "")
	if err != nil || !bytes.Contains(input, []byte("请看 •••，电话•••。")) {
		t.Fatal("model input not masked")
	}
	var reply struct{ Text string }
	if err := modelOutput([]byte("```json\n{\"text\":\"今天去 example.org/leaf。\"}\n```"), &reply, ""); err != nil || reply.Text != "今天去 •••。" {
		t.Fatal("fenced JSON reply not cleaned")
	}
	if err := modelOutput([]byte(`{"text":"\u5bc6\u7801：示例"}`), &reply, ""); err != errPrivate {
		t.Fatal("escaped private output")
	}
	if err := modelOutput([]byte(`{"text":"hello","meta":["`+key+`"]}`), &reply, key); err != errPrivate {
		t.Fatal("credential echoed by model")
	}
	if err := modelOutput([]byte(`{"text":"https://example.org/"}`), &reply, ""); err != errPrivate {
		t.Fatal("unusable generated field")
	}
}
