// Package host connects the desktop to this computer's independent Agent Host.
package host

import (
	"cmp"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Swkings/dsh-Go/internal/version"
	agenthost "github.com/Swkings/dsh-Go/runtime/agent-host"
	bridge "github.com/Swkings/dsh-Go/runtime/bridge/dsh-go-bridge"
)

const entry = "bin/dsh-go-agents.js"

// Only this distribution carries the optional bridge modules. The standalone
// npm package and Flutter host keep their original DSH profile.
var hostSources = [...]embed.FS{agenthost.Files, bridge.Managed}

// The runner keys versions by relative path and bytes, independent of timestamps.
var packageHash = sync.OnceValue(func() string {
	files := make(map[string]embed.FS)
	for _, source := range hostSources {
		fs.WalkDir(source, ".", func(name string, d fs.DirEntry, err error) error {
			if !d.IsDir() {
				files[name] = source
			}
			return nil
		})
	}
	hash := sha256.New()
	for _, name := range slices.Sorted(maps.Keys(files)) {
		b, _ := files[name].ReadFile(name)
		fmt.Fprintf(hash, "%s\x00%d\x00", name, len(b))
		hash.Write(b)
	}
	return fmt.Sprintf("%x", hash.Sum(nil)[:8])
})

var hashPattern = regexp.MustCompile("^[0-9a-f]{16}$")

func newer(candidate, installed string) bool {
	parts := func(s string) []int {
		core, build, _ := strings.Cut(s, "+")
		core, _, _ = strings.Cut(core, "-")
		v := make([]int, 4)
		for i, x := range strings.Split(core, ".") {
			if i < 3 {
				v[i], _ = strconv.Atoi(x)
			}
		}
		v[3], _ = strconv.Atoi(build)
		return v
	}
	return slices.Compare(parts(candidate), parts(installed)) > 0
}

func nodeExecutable(ctx context.Context) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	bundled := filepath.Join(filepath.Dir(exe), "data", "node", "node")
	switch runtime.GOOS {
	case "windows":
		bundled += ".exe"
	case "darwin":
		bundled = filepath.Join(filepath.Dir(exe), "..", "Resources", "node", "bin", "node")
	}
	for _, path := range []string{strings.TrimSpace(os.Getenv("DSH_BUNDLED_NODE")), bundled, "node"} {
		if path == "" {
			continue
		}
		cmd := nodeCommand(ctx, path, "--version")
		b, err := cmd.Output()
		if err == nil {
			major, _, _ := strings.Cut(strings.TrimPrefix(string(b), "v"), ".")
			if v, _ := strconv.Atoi(major); v >= 22 {
				return filepath.Abs(cmd.Path)
			}
		}
	}
	return "", errors.New("node-unavailable: Node.js 22+ required")
}

func (p paths) runHost(ctx context.Context, node, file, action string, opts ...string) error {
	cmd := nodeCommand(ctx, node, append([]string{file, action}, opts...)...)
	cmd.Dir = p.root
	// The installer and detached runner change cwd. Resolve the override once.
	cmd.Env = append(cmd.Environ(), "DSH_GO_HOST_HOME="+p.program)
	// Both stdout (login URL) and stderr (CLI diagnostics) can contain credentials.
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("host-%s-failed: %w", action, err)
	}
	return nil
}

func (p paths) install(ctx context.Context, node, id string) error {
	stage, err := os.MkdirTemp(p.root, "incoming-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	for _, source := range hostSources {
		if err := os.CopyFS(stage, source); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	return p.runHost(ctx, node, filepath.Join(stage, entry), "update", "--id", id)
}

type paths struct {
	root, program, file string
}

func localPaths() (paths, error) {
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		return paths{}, errors.New("host/unsupported-platform")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return paths{}, err
	}
	root := filepath.Join(home, ".dsh-go")
	program, err := filepath.Abs(cmp.Or(strings.TrimSpace(os.Getenv("DSH_GO_HOST_HOME")), filepath.Join(root, "host")))
	if err != nil {
		return paths{}, err
	}
	return paths{
		root:    root,
		program: program,
		file:    filepath.Join(root, "agents", "host.json"),
	}, nil
}

func (p paths) installed() (installedHost, error) {
	var state installedHost
	raw, err := os.ReadFile(filepath.Join(p.program, "state.json"))
	if errors.Is(err, os.ErrNotExist) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	if err := json.Unmarshal(raw, &state); err != nil || !hashPattern.MatchString(state.Current.Hash) {
		return state, errors.New("host-invalid-installation")
	}
	return state, nil
}

// These are the files the original installer checks before reusing a version.
func (p paths) incomplete(hash string) (bool, error) {
	base := filepath.Join(p.program, "versions", hash)
	files := []string{filepath.Join(p.program, "run.mjs"), filepath.Join(base, entry),
		filepath.Join(base, "lib/server.js"), filepath.Join(base, "package.json")}
	if hash == packageHash() {
		for _, name := range []string{"lib/web-owner.js", "lib/web-speech-plugin.js", "lib/web-companion-plugin.js", "lib/web-native-plugin.js", "lib/speech.js"} {
			files = append(files, filepath.Join(base, name))
		}
		for _, dir := range []string{"lib/companion", "lib/native"} {
			modules, _ := bridge.Managed.ReadDir(dir)
			for _, file := range modules {
				files = append(files, filepath.Join(base, dir, file.Name()))
			}
		}
	}
	for _, path := range files {
		if info, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
			return true, nil
		} else if err != nil {
			return false, err
		} else if !info.Mode().IsRegular() {
			return true, nil
		}
	}
	return false, nil
}

// Ensure may bootstrap a clean installation, but never upgrades an existing
// one. An update affects other clients and must be confirmed separately.
func Ensure(ctx context.Context) (*Client, error) {
	p, err := localPaths()
	if err != nil {
		return nil, err
	}
	c, err := discover(ctx, p.file)
	if err == nil || (!errors.Is(err, os.ErrNotExist) && !errors.Is(err, errOffline)) {
		return c, err
	}
	state, err := p.installed()
	if err != nil {
		return nil, err
	}
	node, err := nodeExecutable(ctx)
	if err != nil {
		return nil, err
	}
	hash := state.Current.Hash
	if err := os.MkdirAll(p.root, 0700); err != nil {
		return nil, err
	}
	if hash == "" {
		if err := p.install(ctx, node, version.HostRelease); err != nil {
			return nil, err
		}
		hash = packageHash()
	} else if missing, err := p.incomplete(hash); err != nil {
		return nil, err
	} else if missing {
		return nil, errors.New("host-incomplete")
	}
	cli := filepath.Join(p.program, "versions", hash, entry)
	ctx, cancel := context.WithTimeout(ctx, 75*time.Second)
	defer cancel()
	if err := p.runHost(ctx, node, cli, "start", "--json"); err != nil {
		return nil, err
	}
	return discover(ctx, p.file)
}
