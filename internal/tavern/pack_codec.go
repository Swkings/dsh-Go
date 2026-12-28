package tavern

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/bzip2"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"hash/crc32"
	"io"
	"io/fs"
	"strings"
	"unicode/utf8"

	"github.com/ulikunitz/xz/lzma"
	"golang.org/x/text/encoding/charmap"
)

const (
	packRoot       = "pack.json"
	packMaxEntries = 4096
	packMaxBytes   = 128 << 20
)

// Pack paths are opaque, case-sensitive ZIP keys, even on Windows.
func packPath(name string) bool {
	return name != "." && fs.ValidPath(name) && !strings.ContainsAny(name, "\\:\x00")
}

// Dart's archive decoder prefers a verified Info-ZIP Unicode Path. Otherwise
// it tries UTF-8 (stripping one BOM) before falling back to the ZIP code page.
func packEntryName(f *zip.File) string {
	var unicodePath []byte
	for extra := f.Extra; len(extra) >= 4; {
		id, size := binary.LittleEndian.Uint16(extra), int(binary.LittleEndian.Uint16(extra[2:]))
		if size > len(extra)-4 {
			break
		}
		if id == 0x7075 {
			unicodePath = extra[4 : 4+size]
		}
		extra = extra[4+size:]
	}
	if len(unicodePath) > 5 && unicodePath[0] == 1 && utf8.Valid(unicodePath[5:]) &&
		binary.LittleEndian.Uint32(unicodePath[1:]) == crc32.ChecksumIEEE([]byte(f.Name)) {
		if path := strings.TrimPrefix(string(unicodePath[5:]), "\uFEFF"); path != "" {
			return path
		}
	}
	if !utf8.ValidString(f.Name) {
		name, _ := charmap.CodePage437.NewDecoder().String(f.Name)
		return name
	}
	return strings.TrimPrefix(f.Name, "\uFEFF")
}

func decodePack(raw []byte) (decodedPack, error) {
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return decodedPack{}, errPackInvalid
	}
	if len(archive.File) > packMaxEntries {
		return decodedPack{}, errPackLimit
	}
	archive.RegisterDecompressor(12, func(r io.Reader) io.ReadCloser {
		return io.NopCloser(bzip2.NewReader(r))
	})
	// Account for every entry, including directories and undeclared assets,
	// before inflating anything. Unix link bits also matter on DOS headers.
	remaining := uint64(packMaxBytes)
	members := make(map[string]*zip.File, len(archive.File))
	for _, f := range archive.File {
		if f.UncompressedSize64 > remaining {
			return decodedPack{}, errPackLimit
		}
		remaining -= f.UncompressedSize64
		name := packEntryName(f)
		if f.ExternalAttrs>>16&0xf000 == 0xa000 || f.Flags&1 != 0 ||
			!packPath(strings.TrimSuffix(name, "/")) || members[name] != nil {
			return decodedPack{}, errPackInvalid
		}
		members[name] = f
	}
	files := make(map[string][]byte, len(members))
	for name, f := range members {
		if f.Mode().IsDir() || strings.HasSuffix(name, "/") {
			continue
		}
		// ZIP LZMA omits the length. Bind this member's checked length
		// before Open so both EOS and markerless streams stay bounded.
		if f.Method == 14 {
			archive.RegisterDecompressor(14, func(r io.Reader) io.ReadCloser {
				return io.NopCloser(packLZMA(r, f.UncompressedSize64))
			})
		}
		content, err := readPackFile(f)
		if err != nil {
			return decodedPack{}, err
		}
		files[name] = content
	}
	manifest, err := decodePackManifest(files[packRoot], files)
	if err != nil {
		return decodedPack{}, err
	}
	return decodedPack{
		manifest: manifest, manifestRaw: string(files[packRoot]), files: files,
		archive: bytes.Clone(raw), digest: packDigest(files),
	}, nil
}

// A zip.Decompressor can only report initialization failures through Read.
type packReadError struct{ err error }

func (e packReadError) Read([]byte) (int, error) { return 0, e.err }

func packLZMA(r io.Reader, size uint64) io.Reader {
	// Replace the ZIP SDK version and property length with the classic
	// LZMA header (five property bytes followed by the plaintext length).
	var prefix [4]byte
	var header [lzma.HeaderLen]byte
	if _, err := io.ReadFull(r, prefix[:]); err != nil {
		return packReadError{errPackInvalid}
	}
	props := binary.LittleEndian.Uint16(prefix[2:])
	if _, err := io.ReadFull(r, header[:5]); err != nil || props < 5 {
		return packReadError{errPackInvalid}
	}
	if _, err := io.CopyN(io.Discard, r, int64(props)-5); err != nil {
		return packReadError{errPackInvalid}
	}
	binary.LittleEndian.PutUint64(header[5:], size)
	stream := bufio.NewReader(io.MultiReader(bytes.NewReader(header[:]), r))
	// A markerless empty stream contains only the five zero bytes of the
	// initial range coder. xz would try to decode a nonexistent first symbol.
	empty := false
	if size == 0 {
		p, err := stream.Peek(lzma.HeaderLen + 6)
		empty = err == io.EOF && bytes.Equal(p[lzma.HeaderLen:], []byte{0, 0, 0, 0, 0})
	}
	cfg := lzma.ReaderConfig{DictCap: packMaxBytes}
	src, err := cfg.NewReader(stream)
	if err != nil {
		return packReadError{err}
	}
	if empty {
		return bytes.NewReader(nil)
	}
	return src
}

func readPackFile(f *zip.File) ([]byte, error) {
	src, err := f.Open()
	if err != nil {
		return nil, errPackInvalid
	}
	defer src.Close()
	data := make([]byte, f.UncompressedSize64)
	// archive/zip checks exact size and CRC at EOF, except it treats a zero
	// CRC with no data descriptor as unspecified.
	if _, err = io.ReadFull(src, data); err == nil {
		_, err = io.Copy(io.Discard, src)
	}
	if _, limit := err.(*lzma.ErrDictSize); limit {
		return nil, errPackLimit
	}
	if err != nil || f.CRC32 == 0 && crc32.ChecksumIEEE(data) != 0 {
		return nil, errPackInvalid
	}
	return data, nil
}

func packPaths(files map[string][]byte) []string {
	names := make(storyObject, len(files))
	for path := range files {
		if path != packRoot {
			names[path] = nil
		}
	}
	return storyKeys(names)
}

func packDigest(files map[string][]byte) string {
	h := sha256.New()
	frame := func(data []byte) {
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(data)))
		h.Write(size[:])
		h.Write(data)
	}
	frame([]byte("dshpack-content-v1"))
	frame(files[packRoot])
	for _, name := range packPaths(files) {
		frame([]byte(name))
		frame(files[name])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Only new exports rebuild a ZIP. Installed versions retain the original
// archive, including its manifest formatting, directories and metadata.
func encodePack(manifest storyObject, files map[string][]byte) ([]byte, error) {
	if len(files) >= packMaxEntries {
		return nil, errPackLimit
	}
	remaining := packMaxBytes
	for name, data := range files {
		if !packPath(name) || name == packRoot || strings.HasPrefix(name, "\uFEFF") {
			return nil, errPackInvalid
		}
		if len(data) > remaining {
			return nil, errPackLimit
		}
		remaining -= len(data)
	}
	// JSON encoding would turn a floating 1.0 into the integer token 1.
	switch manifest["formatVersion"] {
	case 1, int64(1), json.Number("1"):
	default:
		return nil, errPackInvalid
	}
	text, err := directJSON(manifest)
	if err != nil {
		return nil, errPackInvalid
	}
	if len(text) > remaining {
		return nil, errPackLimit
	}
	root := []byte(text)
	if _, err := decodePackManifest(root, files); err != nil {
		return nil, err
	}
	var output bytes.Buffer
	z := zip.NewWriter(&output)
	write := func(name string, content []byte) error {
		w, err := z.Create(name)
		if err != nil {
			return err
		}
		_, err = w.Write(content)
		return err
	}
	if err := write(packRoot, root); err != nil {
		return nil, errPackInvalid
	}
	for _, name := range packPaths(files) {
		if err := write(name, files[name]); err != nil {
			return nil, errPackInvalid
		}
	}
	if err := z.Close(); err != nil {
		return nil, errPackInvalid
	}
	return output.Bytes(), nil
}
