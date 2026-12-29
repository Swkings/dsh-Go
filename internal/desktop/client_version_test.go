package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Swkings/dsh-Go/internal/version"
	"go.yaml.in/yaml/v3"
)

func TestDesktopClientVersion(t *testing.T) {
	data, err := os.ReadFile("../../build/config.yml")
	if err != nil {
		t.Fatal(err)
	}
	var build struct{ Info struct{ Version string } }
	if err := yaml.Unmarshal(data, &build); err != nil {
		t.Fatal(err)
	}
	current := new(Service).DesktopClientVersion()
	if current.Version != version.Version || current.Version != build.Info.Version ||
		current.Platform != runtime.GOOS || current.Arch != runtime.GOARCH || current.Supported != (current.filter() != "") {
		t.Fatalf("desktop version %+v, package version %q", current, build.Info.Version)
	}
	// Wails release artifacts from build/desktop.
	for _, tt := range []struct{ platform, arch, pattern, name string }{
		{"windows", "amd64", "*.exe;*.zip", "dsh-go-%s-windows-amd64.zip"},
		{"windows", "amd64", "*.exe;*.zip", "dsh-go-%s-windows-amd64-setup.exe"},
		{"darwin", "arm64", "*.zip;*.dmg", "dsh-go-%s-darwin-arm64.zip"},
		{"darwin", "amd64", "*.zip;*.dmg", "dsh-go-%s-darwin-amd64.zip"},
		{"darwin", "arm64", "*.zip;*.dmg", "dsh-go-%s-darwin-arm64.dmg"},
		{"darwin", "amd64", "*.zip;*.dmg", "dsh-go-%s-darwin-amd64.dmg"},
		{"linux", "amd64", "*.deb;*.tar.gz;*.AppImage", "dsh-go-%s-linux-amd64.tar.gz"},
		{"linux", "amd64", "*.deb;*.tar.gz;*.AppImage", "dsh-go_%s_amd64.deb"},
		{"linux", "amd64", "*.deb;*.tar.gz;*.AppImage", "dsh-go-%s-linux-amd64.AppImage"},
	} {
		client := ClientVersion{Platform: tt.platform, Arch: tt.arch}
		name := fmt.Sprintf(tt.name, build.Info.Version)
		if client.filter() != tt.pattern || client.packageVersion(name) != current.Version {
			t.Errorf("does not accept the packaged %s", name)
		}
	}
}

func TestDesktopPackageDigest(t *testing.T) {
	client := ClientVersion{Version: "2.9.0", Platform: "linux", Arch: "amd64"}
	payload := bytes.Repeat([]byte("local fixture"), 40000)
	digest := fmt.Sprintf("%x", sha256.Sum256(payload))
	dir := t.TempDir()
	for _, tc := range []struct {
		pattern, release string
		comparison       int
		separator        string
	}{
		{"dsh-go-%s-linux-amd64.AppImage", "2.10.0", 1, "  "},
		{"dsh-go-%s-linux-amd64.tar.gz", "2.9.0", 0, " *"},
		{"dsh-go_%s_amd64.deb", "1.10.1", -1, ""},
	} {
		name := fmt.Sprintf(tc.pattern, tc.release)
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, payload, 0600); err != nil {
			t.Fatal(err)
		}
		choose := func(filter string) (string, error) {
			if filter != "*.deb;*.tar.gz;*.AppImage" {
				t.Fatalf("wrong picker %q", filter)
			}
			return path, nil
		}
		line := strings.ToUpper(digest)
		if tc.separator != "" {
			line += tc.separator + name
		}
		got, err := verifyDesktopPackage(t.Context(), client, line+"\r\n", choose)
		want := DesktopPackage{Name: name, Version: tc.release, Comparison: tc.comparison, Matched: true}
		if err != nil || got == nil || *got != want {
			t.Fatalf("%+v, %v", got, err)
		}
		got, err = verifyDesktopPackage(t.Context(), client, strings.Repeat("0", 64), choose)
		if err != nil || got == nil || got.Matched {
			t.Fatalf("wrong digest: %+v, %v", got, err)
		}
	}
}

func TestDesktopPackageAppImageName(t *testing.T) {
	client := ClientVersion{Platform: "linux", Arch: "amd64"}
	for _, name := range []string{
		"dsh-go-linux-x64-2.3.3.AppImage", "dsh-go-2.3.3-linux-arm64.AppImage",
		"dsh-go-2.3.3-linux-amd64.AppImage.sha256", "dsh-go-2.3.3-linux-amd64.appimage",
	} {
		if client.packageVersion(name) != "" {
			t.Errorf("unexpected AppImage name %q", name)
		}
	}
}

func TestDesktopPackageSelection(t *testing.T) {
	client := ClientVersion{Version: "2.3.3", Platform: "darwin", Arch: "arm64"}
	digest := strings.Repeat("1", 64)
	name := "dsh-go-2.3.3-darwin-arm64.zip"
	none := func(string) (string, error) { t.Fatal("must not open a picker"); return "", nil }
	for _, bad := range []string{"", digest[:63], digest + "0", strings.Repeat("g", 64), digest + "\n" + digest, digest + " " + name} {
		if _, err := verifyDesktopPackage(t.Context(), client, bad, none); err != errClientDigest {
			t.Errorf("bad digest accepted: %v", err)
		}
	}
	for _, bad := range []string{
		"../" + name, "dsh-go-2.3.3-darwin-amd64.zip", "dsh-go-2.3.3-windows-amd64.zip",
		"dsh-go-macos-arm64-2.3.3.dmg", "dsh-go-2.3.3-darwin-amd64.dmg", "dsh-go-2.3.3-darwin-arm64.dmg.sha256",
		"dsh-go-2.3-darwin-arm64.zip", "dsh-go-2.03.3-darwin-arm64.zip", name + ".sha256",
	} {
		if _, err := verifyDesktopPackage(t.Context(), client, digest+"  "+bad, none); err != errClientPackage {
			t.Errorf("bad filename accepted: %v", err)
		}
	}
	if _, err := verifyDesktopPackage(t.Context(), ClientVersion{Platform: "linux", Arch: "arm64"}, digest, none); err != errClientPackage {
		t.Errorf("unsupported target: %v", err)
	}
	if result, err := verifyDesktopPackage(t.Context(), client, digest, func(string) (string, error) { return "", nil }); err != nil || result != nil {
		t.Errorf("cancel: %v %v", result, err)
	}
	failed := func(string) (string, error) { return "", errors.New("private") }
	if _, err := verifyDesktopPackage(t.Context(), client, digest, failed); err == nil || err.Error() != "share/dialog" {
		t.Errorf("picker error: %v", err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	choose := func(string) (string, error) { return path, nil }
	if _, err := verifyDesktopPackage(t.Context(), client, digest+"  dsh-go-2.4.0-darwin-arm64.zip", choose); err != errClientPackage {
		t.Errorf("wrong file for checksum line: %v", err)
	}
	wrong := func(string) (string, error) { return path + ".exe", nil }
	if _, err := verifyDesktopPackage(t.Context(), client, digest, wrong); err != errClientPackage {
		t.Errorf("bad selection: %v", err)
	}
	if _, err := verifyDesktopPackage(t.Context(), client, digest, choose); err != errClientRead {
		t.Errorf("missing file: %v", err)
	}
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := verifyDesktopPackage(t.Context(), client, digest, choose); err != errClientRead {
		t.Errorf("non-file: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := verifyDesktopPackage(ctx, client, digest, none); !errors.Is(err, context.Canceled) {
		t.Errorf("cancel before selection: %v", err)
	}
}

func TestDesktopPackageRead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dsh-go-2.3.3-windows-amd64-setup.exe")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := packageDigest(t.Context(), path); err != errClientRead {
		t.Errorf("empty file: %v", err)
	}
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(dir, "link")
		if err := os.Symlink(path, link); err != nil {
			t.Fatal(err)
		}
		if _, err := packageDigest(t.Context(), link); err != errClientRead {
			t.Errorf("symlink: %v", err)
		}
	}
	client := ClientVersion{Version: "2.3.3", Platform: "windows", Arch: "amd64"}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	choose := func(string) (string, error) {
		cancel()
		return path, nil
	}
	if got, err := verifyDesktopPackage(ctx, client, strings.Repeat("f", 64), choose); got != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("canceled read: %+v, %v", got, err)
	}
}
