package desktop

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Swkings/dsh-Go/internal/privacy"
	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	pluginTGZLimit      = 32 << 20
	pluginTarLimit      = 128 << 20
	pluginManifestLimit = 128 << 10
)

var (
	errPluginArchive     = errors.New("plugin-archive/invalid")
	errPluginArchiveSize = errors.New("plugin-archive/too-large")
	pluginPackageName    = regexp.MustCompile(`^(?:@[a-z0-9][a-z0-9._-]*/)?[a-z0-9][a-z0-9._-]*$`)
	pluginPackageVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)
)

type PluginArchive struct {
	Name           string `json:"name"`
	Version        string `json:"version"`
	InstallScripts bool   `json:"installScripts"`
}

// PreviewPluginArchive never accepts a caller-supplied path or hands the
// selected file to the Host. Only the picker can identify a disposable copy.
func (s *Service) PreviewPluginArchive(ctx context.Context) (*PluginArchive, error) {
	var path, name string
	var err error
	if pick := s.imports.pick; pick != nil {
		var release func()
		path, name, release, err = pick(ctx, "plugin")
		if release != nil {
			defer release()
		}
	} else {
		path, err = application.Get().Dialog.OpenFile().CanChooseFiles(true).AddFilter("TGZ", "*.tgz").PromptForSingleSelection()
		name = filepath.Base(path)
	}
	if err != nil {
		return nil, errors.New("share/dialog")
	}
	if path == "" {
		return nil, nil
	}
	preview, err := previewPluginFile(ctx, path, name)
	if mobilePlatform && s.imports.pick == nil && os.Remove(path) != nil {
		return nil, errors.New("plugin-archive/cleanup")
	}
	return preview, err
}

func previewPluginFile(ctx context.Context, path, name string) (*PluginArchive, error) {
	if !strings.EqualFold(filepath.Ext(name), ".tgz") {
		return nil, errPluginArchive
	}
	stat, err := os.Stat(path)
	if err != nil || !stat.Mode().IsRegular() {
		return nil, errors.New("share/read")
	}
	if stat.Size() > pluginTGZLimit {
		return nil, errPluginArchiveSize
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("share/read")
	}
	defer f.Close()
	gz, err := gzip.NewReader(io.LimitReader(f, stat.Size()))
	if err != nil {
		return nil, errPluginArchive
	}
	defer gz.Close()
	input := &io.LimitedReader{R: gz, N: pluginTarLimit + 1}
	preview, err := readPluginTar(ctx, input)
	if input.N == 0 {
		return nil, errPluginArchiveSize
	}
	return preview, err
}

func readPluginTar(ctx context.Context, input io.Reader) (*PluginArchive, error) {
	tr := tar.NewReader(input)
	var manifest []byte
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil || (h.Typeflag != tar.TypeDir && h.Typeflag != tar.TypeReg) {
			return nil, errPluginArchive
		}
		path := strings.TrimSuffix(h.Name, "/")
		if path == "package" && h.Typeflag == tar.TypeDir {
			continue
		}
		if !fs.ValidPath(path) || strings.Contains(path, `\`) || !strings.HasPrefix(path, "package/") {
			return nil, errPluginArchive
		}
		if path != "package/package.json" {
			continue
		}
		if h.Size > pluginManifestLimit {
			return nil, errPluginArchiveSize
		}
		if h.Name != path || h.Typeflag != tar.TypeReg || manifest != nil || h.Size < 1 {
			return nil, errPluginArchive
		}
		manifest, err = io.ReadAll(tr)
		if err != nil {
			return nil, errPluginArchive
		}
	}
	// tar stops at the end marker. Read the gzip footer (including its CRC)
	// and allow only zero padding, never a second hidden package.
	var padding [32768]byte
	for {
		n, err := input.Read(padding[:])
		if len(bytes.Trim(padding[:n], "\x00")) != 0 {
			return nil, errPluginArchive
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errPluginArchive
		}
	}
	return pluginManifest(manifest)
}

func pluginManifest(data []byte) (*PluginArchive, error) {
	// JSON keys in package.json are case-sensitive.
	var pkg map[string]any
	if !utf8.Valid(data) || json.Unmarshal(bytes.TrimPrefix(data, []byte("\uFEFF")), &pkg) != nil {
		return nil, errPluginArchive
	}
	name, _ := pkg["name"].(string)
	version, _ := pkg["version"].(string)
	dsh, _ := pkg["dsh"].(map[string]any)
	if _, ok := dsh["bundle"].(map[string]any); !ok || len(name) > 214 || len(version) > 256 ||
		!pluginPackageName.MatchString(name) || !pluginPackageVersion.MatchString(version) ||
		privacy.UnsafeLabel(name) || privacy.UnsafeLabel(version) {
		return nil, errPluginArchive
	}
	scripts, _ := pkg["scripts"].(map[string]any)
	archive := &PluginArchive{Name: name, Version: version}
	for _, phase := range []string{"preinstall", "install", "postinstall"} {
		if _, ok := scripts[phase]; ok {
			archive.InstallScripts = true
		}
	}
	return archive, nil
}
