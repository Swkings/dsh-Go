package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/Swkings/dsh-Go/internal/version"
	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/mod/semver"
)

type ClientVersion struct {
	Version   string `json:"version"`
	Platform  string `json:"platform"`
	Arch      string `json:"arch"`
	Supported bool   `json:"supported"`
}

type DesktopPackage struct {
	Name       string `json:"name"`
	Version    string `json:"version"`
	Comparison int    `json:"comparison"`
	Matched    bool   `json:"matched"`
}

var (
	errClientDigest      = errors.New("desktop-package/digest")
	errClientPackage     = errors.New("desktop-package/name")
	errClientRead        = errors.New("desktop-package/read")
	clientChecksumLine   = regexp.MustCompile(`^([a-fA-F0-9]{64})(?: [ *]([^[:space:]]+))?$`)
	clientPackageVersion = regexp.MustCompile(`^dsh-go[-_]([0-9]+\.[0-9]+\.[0-9]+)`)
)

// Only Wails targets from build/desktop. Flutter packages have different names.
func (v ClientVersion) filter() string {
	switch v.Platform + "/" + v.Arch {
	case "windows/amd64":
		return "*.exe;*.zip"
	case "darwin/arm64", "darwin/amd64":
		return "*.zip;*.dmg"
	case "linux/amd64":
		return "*.deb;*.tar.gz;*.AppImage"
	}
	return ""
}

func (*Service) DesktopClientVersion() ClientVersion {
	v := ClientVersion{Version: version.Version, Platform: runtime.GOOS, Arch: runtime.GOARCH}
	v.Supported = v.filter() != ""
	return v
}

func (v ClientVersion) packageVersion(name string) string {
	parts := clientPackageVersion.FindStringSubmatch(name)
	if parts == nil || !semver.IsValid("v"+parts[1]) {
		return ""
	}
	release := parts[1]
	base := "dsh-go-" + release + "-" + v.Platform + "-" + v.Arch
	switch v.Platform {
	case "windows":
		if name == base+"-setup.exe" || name == base+".zip" {
			return release
		}
	case "darwin":
		if name == base+".zip" || name == base+".dmg" {
			return release
		}
	case "linux":
		if name == base+".tar.gz" || name == base+".AppImage" || name == "dsh-go_"+release+"_"+v.Arch+".deb" {
			return release
		}
	}
	return ""
}

// The webview cannot supply a path. Nothing is extracted, launched, sent to
// a connected Host or remembered, including the user-provided checksum.
func (s *Service) VerifyDesktopPackage(ctx context.Context, expectedSHA256 string) (*DesktopPackage, error) {
	return verifyDesktopPackage(ctx, s.DesktopClientVersion(), expectedSHA256, func(filter string) (string, error) {
		app := application.Get()
		return app.Dialog.OpenFile().CanChooseFiles(true).AddFilter("DSH Go (Wails)", filter).
			AttachToWindow(app.Window.Current()).PromptForSingleSelection()
	})
}

func verifyDesktopPackage(ctx context.Context, client ClientVersion, expected string, choose func(string) (string, error)) (*DesktopPackage, error) {
	filter := client.filter()
	if filter == "" {
		return nil, errClientPackage
	}
	// sha256sum separates the digest and filename with two spaces (text)
	// or a space and an asterisk (binary). Never treat the name as a path.
	line := clientChecksumLine.FindStringSubmatch(strings.TrimSpace(expected))
	if line == nil {
		return nil, errClientDigest
	}
	if line[2] != "" && client.packageVersion(line[2]) == "" {
		return nil, errClientPackage
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := choose(filter)
	if err != nil {
		return nil, errors.New("share/dialog")
	}
	if path == "" {
		return nil, nil
	}
	name := filepath.Base(path)
	release := client.packageVersion(name)
	if release == "" || (line[2] != "" && line[2] != name) {
		return nil, errClientPackage
	}
	digest, err := packageDigest(ctx, path)
	if err != nil {
		return nil, err
	}
	return &DesktopPackage{Name: name, Version: release,
		Comparison: semver.Compare("v"+release, "v"+client.Version), Matched: strings.EqualFold(hex.EncodeToString(digest), line[1])}, nil
}

func packageDigest(ctx context.Context, path string) ([]byte, error) {
	start, err := os.Lstat(path)
	if err != nil || !start.Mode().IsRegular() || start.Size() == 0 {
		return nil, errClientRead
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, errClientRead
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(start, opened) {
		return nil, errClientRead
	}
	hash := sha256.New()
	buf := make([]byte, 128*1024)
	for remaining := start.Size(); remaining > 0; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		n, err := io.ReadFull(file, buf[:min(remaining, int64(len(buf)))])
		if err != nil {
			return nil, errClientRead
		}
		hash.Write(buf[:n])
		remaining -= int64(n)
	}
	// A browser may still be downloading the package or replacing the file.
	end, err := os.Lstat(path)
	if err != nil || !os.SameFile(start, end) || start.Size() != end.Size() || !start.ModTime().Equal(end.ModTime()) {
		return nil, errClientRead
	}
	return hash.Sum(nil), nil
}
