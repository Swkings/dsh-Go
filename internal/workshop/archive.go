package workshop

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"hash/crc32"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/unicode/norm"
)

// json.Unmarshal normally replaces duplicate names. Reject them at every
// nesting level, including names written using Unicode escapes.
func strict(b []byte) bool {
	if !utf8.Valid(b) || !json.Valid(b) {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(b))
	var value func(int) bool
	value = func(level int) bool {
		t, err := d.Token()
		if err != nil {
			return false
		}
		if t != json.Delim('{') && t != json.Delim('[') {
			return true
		}
		if level >= 60 {
			return false
		}
		keys := map[string]bool{}
		for d.More() {
			if t == json.Delim('{') {
				k, e := d.Token()
				name := str(k)
				if e != nil || keys[name] {
					return false
				}
				keys[name] = true
			}
			if !value(level + 1) {
				return false
			}
		}
		_, err = d.Token()
		return err == nil
	}
	return value(0)
}

func alias(s string) string { return cases.Fold().String(norm.NFC.String(s)) }

type reader func(string, int) ([]byte, error)

// Never extract arbitrary ZIP members. Validate the directory and the
// corresponding local header before reading even a referenced file.
func inspect(raw []byte) (map[string]*zip.File, error) {
	le := binary.LittleEndian
	end := bytes.LastIndex(raw, []byte("PK\x05\x06"))
	if end < 0 || len(raw) > MaxArchive || len(raw)-end < 22 {
		return nil, badPack
	}
	h := raw[end:]
	count := int(le.Uint16(h[10:]))
	pos := int(le.Uint32(h[16:]))
	if len(h) != 22+int(le.Uint16(h[20:])) || le.Uint32(h[4:]) != 0 || int(le.Uint16(h[8:])) != count || count > 256 ||
		pos < 0 || pos+int(le.Uint32(h[12:])) != end {
		return nil, badPack
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(z.File) != count {
		return nil, badPack
	}
	var expanded uint64
	var spans [][2]int
	names := map[string]bool{}
	files := map[string]*zip.File{}
	start := pos
	for _, f := range z.File {
		if end-pos < 46 {
			return nil, badPack
		}
		h = raw[pos:]
		n := int(le.Uint16(h[28:]))
		off := int(le.Uint32(h[42:]))
		pos += 46 + n + int(le.Uint16(h[30:])) + int(le.Uint16(h[32:]))
		if off < 0 || off > start-30 || pos > end || le.Uint16(h[34:]) != 0 {
			return nil, badPack
		}
		lh := raw[off:]
		data := off + 30 + n + int(le.Uint16(lh[28:]))
		if string(lh[:4]) != "PK\x03\x04" || int(le.Uint16(lh[26:])) != n || data > start || le.Uint16(lh[8:]) != f.Method ||
			le.Uint16(lh[6:]) != f.Flags || string(lh[30:30+n]) != f.Name || f.CompressedSize64 > uint64(start-data) {
			return nil, badPack
		}
		spans = append(spans, [2]int{off, data + int(f.CompressedSize64)})
		name := f.Name
		if f.Flags&0x800 == 0 {
			name, _ = charmap.CodePage437.NewDecoder().String(name)
		}
		base := strings.TrimSuffix(name, "/")
		key := alias(base)
		if !fs.ValidPath(base) || base == "." || strings.ContainsAny(name, ":\\\x00") || names[key] ||
			f.Flags&1 != 0 || f.Method != zip.Store && f.Method != zip.Deflate || f.UncompressedSize64 > MaxArchive-expanded {
			return nil, badPack
		}
		names[key] = true
		expanded += f.UncompressedSize64
		if strings.HasSuffix(name, "/") && f.Mode().Type() == fs.ModeDir {
			continue
		}
		if !f.Mode().IsRegular() {
			return nil, badPack
		}
		files[name] = f
	}
	slices.SortFunc(spans, func(a, b [2]int) int { return a[0] - b[0] })
	for i := 1; i < len(spans); i++ {
		if spans[i][0] < spans[i-1][1] {
			return nil, badPack
		}
	}
	if pos != end {
		return nil, badPack
	}
	return files, nil
}

func unpack(raw []byte) (*pack, error) {
	files, err := inspect(raw)
	if err != nil {
		return nil, err
	}
	var name, kind string
	for k := range files {
		base := path.Base(k)
		if strings.Count(k, "/") > 1 || base != "theme.json" && base != "pack.json" {
			continue
		}
		if name != "" {
			return nil, badPack
		}
		name = k
		kind = "theme"
		if base == "pack.json" {
			kind = "pet"
		}
	}
	if name == "" {
		return nil, badPack
	}
	root := strings.TrimSuffix(name, path.Base(name))
	read := func(n string, limit int) ([]byte, error) {
		f := files[root+n]
		if f == nil || limit <= 0 || f.UncompressedSize64 > uint64(limit) {
			return nil, badPack
		}
		r, err := f.Open()
		if err != nil {
			return nil, badPack
		}
		defer r.Close()
		b, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
		if err != nil || len(b) > limit || uint64(len(b)) != f.UncompressedSize64 || crc32.ChecksumIEEE(b) != f.CRC32 {
			return nil, badPack
		}
		return b, nil
	}
	b, err := read(path.Base(name), 256<<10)
	if err != nil || !strict(b) || kind == "theme" && len(b) > 128<<10 {
		return nil, badPack
	}
	var m object
	if json.Unmarshal(b, &m) != nil {
		return nil, badPack
	}
	p, err := parse(kind, m, read)
	if err != nil {
		return nil, err
	}
	p.entry.Size = len(raw)
	p.entry.SHA = digest(raw)
	return p, nil
}

func (p *pack) zip() ([]byte, error) {
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	manifest, err := json.Marshal(p.manifest)
	if err != nil || len(manifest) > 256<<10 || p.entry.Kind == "theme" && len(manifest) > 128<<10 {
		return nil, badPack
	}
	names := make([]string, 0, len(p.assets))
	for k := range p.assets {
		names = append(names, k)
	}
	slices.Sort(names)
	base := "theme.json"
	if p.entry.Kind == "pet" {
		base = "pack.json"
	}
	for _, name := range append(names, base) {
		data := p.assets[name]
		if name == base {
			data = manifest
		}
		out, err := w.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return nil, storage
		}
		if _, err = out.Write(data); err != nil {
			return nil, storage
		}
	}
	if w.Close() != nil {
		return nil, storage
	}
	return b.Bytes(), nil
}
