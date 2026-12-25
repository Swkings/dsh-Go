package live2d

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"slices"
	"strings"
	"unicode/utf16"
)

type packFile struct {
	stat fs.FileInfo
	hash string
}

type packFS struct {
	root  *os.Root
	files map[string]packFile
	info  Pack
}

// Allow an explicit replacement of a damaged installation without exposing
// its unverified metadata. Never turn a link or an I/O error into permission
// to delete. Use metadata here since the pack may exceed the byte limit.
func damagedPack(dir *os.Root, problem error) (*Pack, error) {
	sum := sha256.New()
	fmt.Fprintln(sum, problem)
	if err := inspectFiles(dir, sum); err != nil {
		return nil, err
	}
	return &Pack{Problem: problem.Error(), Revision: hex.EncodeToString(sum.Sum(nil))}, nil
}

func removablePack(home *os.Root) (bool, error) {
	dir, err := openDirectory(home, "pack")
	if err == errNotInstalled {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer dir.Close()
	return true, inspectFiles(dir, io.Discard)
}

func inspectFiles(dir *os.Root, metadata io.Writer) error {
	return fs.WalkDir(dir.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return errStorage
		}
		info, err := d.Info()
		if err != nil {
			return errStorage
		}
		if !info.IsDir() {
			if !info.Mode().IsRegular() {
				return errUnsafe
			}
			f, err := openFile(dir, name, info)
			if err != nil {
				return err
			}
			f.Close()
		}
		fmt.Fprintf(metadata, "%s\x00%d %d %d\n", name, info.Mode(), info.Size(), info.ModTime().UnixNano())
		return nil
	})
}

func (p *packFS) Close() error { return p.root.Close() }

type asset struct {
	*bytes.Reader
	stat fs.FileInfo
}

func (f *asset) Stat() (fs.FileInfo, error) { return f.stat, nil }
func (f *asset) Close() error               { return nil }

func openFile(root *os.Root, name string, stat fs.FileInfo) (*os.File, error) {
	now, err := root.Lstat(name)
	if err != nil || !now.Mode().IsRegular() || !os.SameFile(now, stat) {
		return nil, errUnsafe
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, errStorage
	}
	info, err := f.Stat()
	if err != nil || !os.SameFile(info, stat) || info.Size() != stat.Size() || !info.ModTime().Equal(stat.ModTime()) {
		f.Close()
		return nil, errUnsafe
	}
	return f, nil
}

func (p *packFS) Open(name string) (fs.File, error) {
	item, ok := p.files[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	file, err := openFile(p.root, name, item.stat)
	if err != nil {
		return nil, err
	}
	code := strings.HasPrefix(name, "runtime/")
	if !code && !strings.HasSuffix(strings.ToLower(name), ".json") {
		return file, nil
	}
	defer file.Close()
	if !code && item.stat.Size() > maxJSONBytes {
		return nil, errTooLarge
	}
	// Validate the very bytes returned to the renderer, including after the
	// server starts. Never hand out a mutable descriptor to executable code.
	data, err := io.ReadAll(io.LimitReader(file, item.stat.Size()+1))
	if err != nil {
		return nil, errStorage
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != item.hash {
		if code {
			return nil, errRuntime
		}
		return nil, errModel
	}
	return &asset{bytes.NewReader(data), item.stat}, nil
}

// JavaScript and Dart sort by UTF-16 code unit before hashing each
// name + NUL + lowercase SHA-256 + newline record.
func fileDigest(files map[string]packFile) string {
	names := slices.SortedFunc(maps.Keys(files), func(a, b string) int {
		return slices.Compare(utf16.Encode([]rune(a)), utf16.Encode([]rune(b)))
	})
	sum := sha256.New()
	for _, name := range names {
		fmt.Fprintf(sum, "%s\x00%s\n", name, files[name].hash)
	}
	return hex.EncodeToString(sum.Sum(nil))
}

func (p *packFS) scan(ctx context.Context, folder string) error {
	info, err := p.root.Lstat(folder)
	if errors.Is(err, fs.ErrNotExist) {
		if folder == "runtime" {
			return errNoRuntime
		}
		return errNoModel
	}
	if err != nil {
		return errStorage
	}
	if !info.IsDir() {
		return errUnsafe
	}
	aliases := map[string]bool{}
	var size int64
	return fs.WalkDir(p.root.FS(), folder, func(name string, d fs.DirEntry, readErr error) error {
		if readErr != nil {
			return errStorage
		}
		if d.IsDir() {
			return nil
		}
		stat, err := d.Info()
		if err != nil {
			return errStorage
		}
		if !stat.Mode().IsRegular() {
			return errForbidden
		}
		alias := nameAlias(name)
		if !safeName(name) || aliases[alias] {
			return errUnsafe
		}
		aliases[alias] = true
		if folder == "character" && !characterData(name) {
			return errForbidden
		}
		if len(aliases) > maxPackFiles || stat.Size() > MaxPackBytes-size {
			return errTooLarge
		}
		size += stat.Size()
		file, err := openFile(p.root, name, stat)
		if err != nil {
			return err
		}
		defer file.Close()
		hash := sha256.New()
		if err := copyExact(ctx, hash, file, stat.Size(), errStorage); err != nil {
			return err
		}
		p.files[name] = packFile{stat, hex.EncodeToString(hash.Sum(nil))}
		return nil
	})
}

func runtimeFiles(ctx context.Context, dir *os.Root, pin string) (*packFS, error) {
	p := &packFS{root: dir, files: make(map[string]packFile)}
	if err := p.scan(ctx, "runtime"); err != nil {
		return nil, err
	}
	if fileDigest(p.files) != pin {
		return nil, errRuntime
	}
	return p, nil
}

func validatePack(ctx context.Context, dir *os.Root, pin string) (*packFS, error) {
	p, err := runtimeFiles(ctx, dir, pin)
	if err != nil {
		return nil, err
	}
	if err := p.scan(ctx, "character"); err != nil {
		return nil, err
	}
	if err := p.character(ctx); err != nil {
		return nil, err
	}
	p.info.Revision = fileDigest(p.files)
	return p, nil
}

func copyRuntime(ctx context.Context, stage *os.Root, source, pin string) error {
	home, err := openHome(source, false)
	if err == errNotInstalled {
		return errNoRuntime
	}
	if err != nil {
		return err
	}
	defer home.Close()
	current, err := openDirectory(home, "pack")
	if err == errNotInstalled {
		return errNoRuntime
	}
	if err != nil {
		return err
	}
	defer current.Close()
	runtime, err := runtimeFiles(ctx, current, pin)
	if err != nil {
		return err
	}
	for name, item := range runtime.files {
		f, err := openFile(current, name, item.stat)
		if err != nil {
			return err
		}
		err = writeMember(ctx, stage, name, f, item.stat.Size(), errStorage)
		f.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
