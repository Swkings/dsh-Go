package live2d

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

func safeName(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, ":\\\x00")
}

func nameAlias(name string) string { return cases.Fold().String(norm.NFC.String(name)) }

func characterData(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".json", ".moc3", ".png", ".jpg", ".jpeg", ".webp", ".wav", ".mp3", ".txt", ".md":
		return true
	}
	return false
}

func modelFile(name string) bool { return strings.HasSuffix(strings.ToLower(name), ".model3.json") }

type member struct {
	name   string
	source *zip.File
}

// A plain model archive often includes the editor's project files. Only
// import its data. A structured pack must obey the complete layout.
func targets(archive *zip.Reader) ([]member, error) {
	var files []member
	var top string
	var structured, model, legacy bool
	for _, f := range archive.File {
		if f.Mode()&fs.ModeSymlink != 0 {
			return nil, errForbidden
		}
		name := strings.TrimSuffix(f.Name, "/")
		if !safeName(name) {
			return nil, errUnsafe
		}
		if f.FileInfo().IsDir() || strings.HasPrefix(name, "__MACOSX/") || path.Base(name) == ".DS_Store" {
			continue
		}
		if !f.Mode().IsRegular() {
			return nil, errForbidden
		}
		if len(files) >= maxPackFiles {
			return nil, errTooLarge
		}
		if len(files) == 0 {
			if first, _, ok := strings.Cut(name, "/"); ok {
				top = first + "/"
			}
		} else if !strings.HasPrefix(name, top) {
			top = ""
		}
		structured = structured || strings.HasPrefix(name, "character/") || strings.HasPrefix(name, "runtime/")
		model = model || modelFile(name)
		legacy = legacy || strings.HasSuffix(strings.ToLower(name), ".moc")
		files = append(files, member{name, f})
	}
	if len(files) == 0 {
		return nil, errNotPack
	}
	if !structured && !model {
		if legacy {
			return nil, errLegacy
		}
		return nil, errNoModel
	}
	aliases := make(map[string]bool)
	var declared uint64
	out := files[:0]
	for _, item := range files {
		name := item.name
		if !structured {
			if !characterData(name) {
				continue
			}
			name = "character/" + strings.TrimPrefix(name, top)
		}
		if strings.HasPrefix(name, "character/") {
			if !characterData(name) {
				return nil, errForbidden
			}
		} else if !strings.HasPrefix(name, "runtime/") {
			return nil, errUnsafe
		}
		alias := nameAlias(name)
		if aliases[alias] || (alias == "character/index.json" || alias == "character/character.json") && alias != name {
			return nil, errUnsafe
		}
		aliases[alias] = true
		if item.source.UncompressedSize64 > MaxPackBytes-declared {
			return nil, errTooLarge
		}
		declared += item.source.UncompressedSize64
		out = append(out, member{name, item.source})
	}
	return out, nil
}

func unpack(ctx context.Context, stage *os.Root, source string) (bool, error) {
	stat, err := os.Lstat(source)
	if err != nil {
		return false, errStorage
	}
	if !stat.Mode().IsRegular() {
		return false, errUnsafe
	}
	if stat.Size() > MaxPackBytes {
		return false, errTooLarge
	}
	file, err := os.Open(source)
	if err != nil {
		return false, errStorage
	}
	defer file.Close()
	archive, err := zip.NewReader(file, stat.Size())
	if errors.Is(err, zip.ErrInsecurePath) {
		return false, errUnsafe
	}
	if err != nil {
		return false, errNotPack
	}
	files, err := targets(archive)
	if err != nil {
		return false, err
	}
	var provided, metadata bool
	var index []string
	var model string
	for _, item := range files {
		if ctx.Err() != nil {
			return false, errCancelled
		}
		body, err := item.source.Open()
		if err != nil {
			return false, errNotPack
		}
		err = writeMember(ctx, stage, item.name, body, int64(item.source.UncompressedSize64), errNotPack)
		body.Close()
		if err != nil {
			return false, err
		}
		name, character := strings.CutPrefix(item.name, "character/")
		if !character {
			provided = true
			continue
		}
		index = append(index, name)
		metadata = metadata || name == "character.json"
		if modelFile(name) && (model == "" || strings.Count(name, "/") < strings.Count(model, "/")) {
			model = name
		}
	}
	if model == "" {
		return false, errNoModel
	}
	if !metadata {
		base := path.Base(model)
		data, _ := json.Marshal(map[string]any{"schema": 1, "model": model, "name": base[:len(base)-len(".model3.json")]})
		if stage.WriteFile("character/character.json", data, 0600) != nil {
			return false, errStorage
		}
		index = append(index, "character.json")
	}
	// Match the original index order (including a supplied index.json name)
	// but never trust an index supplied by the archive.
	data, _ := json.Marshal(index)
	if stage.WriteFile("character/index.json", data, 0600) != nil {
		return false, errStorage
	}
	return provided, nil
}

func writeMember(ctx context.Context, stage *os.Root, name string, src io.Reader, size int64, badSource error) error {
	if stage.MkdirAll(path.Dir(name), 0700) != nil {
		return errStorage
	}
	dst, err := stage.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return errStorage
	}
	err = copyExact(ctx, dst, src, size, badSource)
	if closeErr := dst.Close(); err == nil && closeErr != nil {
		return errStorage
	}
	return err
}

func copyExact(ctx context.Context, to io.Writer, src io.Reader, size int64, badSource error) error {
	buf := make([]byte, 32<<10)
	for {
		if ctx.Err() != nil {
			return errCancelled
		}
		n, err := src.Read(buf)
		size -= int64(n)
		if size < 0 {
			return badSource
		}
		if n > 0 {
			if _, writeErr := to.Write(buf[:n]); writeErr != nil {
				return errStorage
			}
		}
		if err == io.EOF && size == 0 {
			return nil
		}
		if err != nil {
			return badSource
		}
	}
}
