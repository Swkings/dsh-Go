//go:build server && ohos

package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"testing"
)

func TestPluginArchivePicker(t *testing.T) {
	const manifest = `{"name":"example","version":"1.2.3","scripts":{"postinstall":"private"},"dsh":{"bundle":{}}}`
	var data bytes.Buffer
	gz := gzip.NewWriter(&data)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "package/package.json", Size: int64(len(manifest))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(manifest)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	view := openTavern(t)
	view.start("PreviewPluginArchive")
	file := view.stage("plugin", "private.tgz", data.Bytes())
	row := view.result("").(map[string]any)
	if len(row) != 3 || row["name"] != "example" || row["version"] != "1.2.3" || row["installScripts"] != true {
		t.Fatal("unexpected projection")
	}
	removedInput(t, file)
	view.start("PreviewPluginArchive")
	file = view.stage("plugin", "private.tgz", []byte("private"))
	view.result("plugin-archive/invalid")
	removedInput(t, file)
	view.start("PreviewPluginArchive")
	cmd, path := view.pick("plugin")
	view.answer(cmd, map[string]string{"name": "", "error": ""})
	if view.result("") != nil {
		t.Fatal("picker cancellation")
	}
	removedInput(t, path)
}
