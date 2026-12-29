package desktop

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const archivePackage = `{"name":"@demo/quiet","version":"1.2.3-rc.1+build","dsh":{"bundle":{}},"scripts":{"postinstall":"private-script"},"source":"private-origin"}`

type pluginMember struct {
	name, body string
	kind       byte
}

func makePluginArchive(t *testing.T, members ...pluginMember) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	tw := tar.NewWriter(z)
	for _, member := range members {
		h := &tar.Header{Name: member.name, Size: int64(len(member.body)), Typeflag: member.kind}
		if member.kind == tar.TypeSymlink || member.kind == tar.TypeLink {
			h.Linkname = "outside"
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(member.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPluginArchivePreview(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "input")
	data := makePluginArchive(t, pluginMember{"package/", "", tar.TypeDir}, pluginMember{"package/package.json", archivePackage, tar.TypeReg}, pluginMember{"package/private.js", "private-script", tar.TypeReg})
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	var s Service
	released := false
	s.imports.pick = func(_ context.Context, kind string) (string, string, func(), error) {
		if kind != "plugin" {
			t.Fatal(kind)
		}
		return path, "different.TGZ", func() { released = true }, nil
	}
	preview, err := s.PreviewPluginArchive(t.Context())
	raw, _ := json.Marshal(preview)
	if err != nil || !released || string(raw) != `{"name":"@demo/quiet","version":"1.2.3-rc.1+build","installScripts":true}` {
		t.Fatal("bad preview or extra fields", err)
	}
	if rows, err := os.ReadDir(dir); err != nil || len(rows) != 1 {
		t.Fatal("unexpected extraction")
	}
	if b, err := os.ReadFile(path); err != nil || !bytes.Equal(b, data) {
		t.Fatal("user input changed")
	}
	s.imports.pick = func(context.Context, string) (string, string, func(), error) { return "", "", nil, nil }
	if got, err := s.PreviewPluginArchive(t.Context()); err != nil || got != nil {
		t.Fatal("picker cancellation")
	}
	s.imports.pick = func(context.Context, string) (string, string, func(), error) {
		return "", "", nil, errors.New("private picker path")
	}
	if got, err := s.PreviewPluginArchive(t.Context()); got != nil || err == nil || err.Error() != "share/dialog" {
		t.Fatal("picker failure disclosure")
	}
}

func TestPluginArchiveLayout(t *testing.T) {
	manifest := pluginMember{"package/package.json", archivePackage, tar.TypeReg}
	valid := makePluginArchive(t, manifest)
	corrupt := bytes.Clone(valid)
	corrupt[len(corrupt)-8] ^= 1
	for _, tt := range []struct {
		name string
		tgz  []byte
		err  error
	}{
		{"missing", makePluginArchive(t), errPluginArchive},
		{"corrupt", corrupt, errPluginArchive},
		{"truncated", valid[:len(valid)-4], errPluginArchive},
		{"stacked", bytes.Repeat(valid, 2), errPluginArchive},
		{"duplicate", makePluginArchive(t, manifest, manifest), errPluginArchive},
		{"alias", makePluginArchive(t, manifest, pluginMember{"package//package.json", "{}", tar.TypeReg}), errPluginArchive},
		{"traversal", makePluginArchive(t, manifest, pluginMember{"package/../file", "", tar.TypeReg}), errPluginArchive},
		{"outside", makePluginArchive(t, manifest, pluginMember{"elsewhere/file", "", tar.TypeReg}), errPluginArchive},
		{"separator", makePluginArchive(t, manifest, pluginMember{`package/dir\file`, "", tar.TypeReg}), errPluginArchive},
		{"symlink", makePluginArchive(t, manifest, pluginMember{"package/link", "", tar.TypeSymlink}), errPluginArchive},
		{"hardlink", makePluginArchive(t, manifest, pluginMember{"package/link", "", tar.TypeLink}), errPluginArchive},
		{"large-manifest", makePluginArchive(t, pluginMember{manifest.name, strings.Repeat(" ", pluginManifestLimit+1), tar.TypeReg}), errPluginArchiveSize},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "input")
			if err := os.WriteFile(path, tt.tgz, 0600); err != nil {
				t.Fatal(err)
			}
			if got, err := previewPluginFile(t.Context(), path, "fixture.tgz"); got != nil || err != tt.err {
				t.Fatal("unexpected preview", err)
			}
		})
	}
}

func TestPluginArchiveManifest(t *testing.T) {
	for _, bad := range []string{
		strings.Replace(archivePackage, "@demo/quiet", "../test", 1),
		strings.Replace(archivePackage, "@demo/quiet", strings.Repeat("a", 215), 1),
		strings.Replace(archivePackage, "1.2.3-rc.1+build", "latest", 1),
		strings.Replace(archivePackage, "bundle", "Bundle", 1),
		strings.Replace(archivePackage, "{}", "[]", 1),
		strings.Replace(archivePackage, "private-origin", "\xff", 1),
	} {
		if _, err := pluginManifest([]byte(bad)); err != errPluginArchive {
			t.Fatal("accepted malformed manifest")
		}
	}
	for _, phase := range []string{"preinstall", "install", "postinstall", "test"} {
		info, err := pluginManifest([]byte(strings.Replace(archivePackage, "postinstall", phase, 1)))
		if err != nil || info.InstallScripts != (phase != "test") {
			t.Fatal("wrong install script flag", phase)
		}
	}
}

func TestPluginArchiveSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "input.tgz")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, pluginTGZLimit+1); err != nil {
		t.Fatal(err)
	}
	if _, err := previewPluginFile(t.Context(), path, path); err != errPluginArchiveSize {
		t.Fatal("compressed limit", err)
	}
	// Zero tar padding is valid but must still count against the expanded size.
	raw := makePluginArchive(t, pluginMember{"package/package.json", archivePackage, tar.TypeReg})
	var buf bytes.Buffer
	z := gzip.NewWriter(&buf)
	var block [1 << 16]byte
	if _, err := z.Write(block[:]); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	padding := bytes.Repeat(buf.Bytes(), pluginTarLimit/len(block))
	if err := os.WriteFile(path, append(raw, padding...), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := previewPluginFile(t.Context(), path, path); err != errPluginArchiveSize {
		t.Fatal("expanded limit", err)
	}
}
