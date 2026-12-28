package tavern

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"slices"
	"testing"
)

// encodeGameplayPack from the original Dart engine, dated 2026-11-14 UTC.
// U+10000 sorts before U+E000 in Dart. The unknown numeric field cannot
// round-trip through a float64, and the packId starts with a literal BOM.
func TestPackCodecDart(t *testing.T) {
	const fixture = "UEsDBBQAAAgIAABAbl25f+KFTAAAAGQAAAAJAAAAcGFjay5qc29uq1ZKyy/KTSwJSy0qzszPU7Iy1FEqSEzO9kxRslJ6v3v/s63dL9ZPVYIIwhUpWRoYmBtaWhqZmpibGFhaGivpgMxJzUzPU7JCl6sFAFBL" +
		"AwQUAAAICAAAQG5dAAAAAAIAAAAAAAAABQAAAGEv56m6AwBQSwMEFAAACAgAAEBuXZJCzLYEAAAAAgAAAAQAAADwkICAY2QCAFBLAwQUAAAICAAAQG5dAAAA/wMAAAABAAAAAwAAAO6AgPsPAFBL" +
		"AQIUABQAAAgIAABAbl25f+KFTAAAAGQAAAAJAAkAAAAAAAAAAACkAQAAAABwYWNrLmpzb25VVAUAAYCk92pQSwECKAAUAAAICAAAQG5dAAAAAAIAAAAAAAAABQAJAAAAAAAAAAAApAFzAAAAYS/nqbpVVAUAAYCk92pQSwEC" +
		"KAAUAAAICAAAQG5dkkLMtgQAAAACAAAABAAJAAAAAAAAAAAApAGYAAAA8JCAgFVUBQABgKT3alBLAQIoABQAAAgIAABAbl0AAAD/AwAAAAEAAAADAAkAAAAAAAAAAACkAb4AAADugIBVVAUAAYCk92pQSwUGAAAAAAQABADxAAAA4gAAAAAA"
	raw, err := base64.StdEncoding.DecodeString(fixture)
	if err != nil {
		t.Fatal(err)
	}
	p, err := decodePack(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.digest != "5116f70a2f105b7887bd12e50313146dba30f394099466bbb3728fd90b36d8ac" ||
		p.manifest["packId"] != "\uFEFF测试" || p.manifest["foreign"] != json.Number("9007199254740993") ||
		string(p.files[packRoot]) != p.manifestRaw || !bytes.Equal(p.archive, raw) {
		t.Fatal("lost Dart archive identity", p.digest)
	}
	clear(raw)
	if base64.StdEncoding.EncodeToString(p.archive) != fixture || !bytes.Equal(p.files["𐀀"], []byte{1, 2}) {
		t.Fatal("the caller still owns the imported archive")
	}
	delete(p.files, packRoot)
	out, err := encodePack(p.manifest, p.files)
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := decodePack(out)
	if err != nil || !stateEqual(reopened.manifest, p.manifest) ||
		reopened.digest != "701685b2bbc917920a310bcc5589f708b7c285da59e49a373cf0a2681567dee6" {
		t.Fatal("Dart digest for the newly ordered manifest", reopened.digest, err)
	}
	z, err := zip.NewReader(bytes.NewReader(out), int64(len(out)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
	}
	if !slices.Equal(names, []string{packRoot, "a/空", "𐀀", "\ue000"}) {
		t.Fatal("unexpected ZIP order", names)
	}
}

const packCodecRoot = `{"formatVersion":1,"packId":"demo","packVersion":"1"}`

// Dart archive 4.6.0 ZipEncoder with CompressionType.bzip2 on both entries.
// The digest is from the original engine's decodeGameplayPack.
func TestPackCodecDartBzip2(t *testing.T) {
	const fixture = "UEsDBBQAAAgMAABAbl3+SsUqWAAAADUAAAAJAAAAcGFjay5qc29uQlpoOTFBWSZTWYQzY0cAABmfgBAEIBAAIAEALyvcCiAAVFGjIGjTI0EqmT1PSNNNqPU/VENF6VTliw1NIFJOTp8ZKo7FMl0LcbYcw4/F3JFOFCQhDNjRwFBLAwQU" +
		"AAAIDAAAQG5dcStztC4AAAAGAAAABAAAAG5vdGVCWmg5MUFZJlNZCWKZAwAAAgBxAwAQAAEAACAgACGDQZoAtxxdyRThQkAlimQMUEsBAhQAFAAACAwAAEBuXf5KxSpYAAAANQAAAAkACQAAAAAAAAAAAKQBAAAAAHBhY2suanNv" +
		"blVUBQABgKT3alBLAQIUABQAAAgMAABAbl1xK3O0LgAAAAYAAAAEAAkAAAAAAAAAAACkAX8AAABub3RlVVQFAAGApPdqUEsFBgAAAAACAAIAewAAAM8AAAAAAA=="
	raw, offset := checkDartCompression(t, fixture, "1", "40f35a031218653a78f4f7337dac22782c95fb682e6be9f88f27d68c3ca56bad")
	raw[offset] ^= 1
	if _, err := decodePack(raw); err != errPackInvalid {
		t.Fatal("invalid BZip2 stream", err)
	}
}

// Dart archive 4.6.0 re-encoded a Python ZIP_LZMA archive, preserving the
// original compressed streams. Its encoder alone falls back to Deflate.
func TestPackCodecDartLZMA(t *testing.T) {
	const fixture = "UEsDBD8AAggOAABAbl2n9IMoPQAAADUAAAAJAAAAcGFjay5qc29uCQQFAF0AAIAAAD2IiMc0K23NZHBzlSLxtN3M4PwEAwdUBoz83LEEUuR7hwiiC025zHZ5lnBu+MP//pH8AFBLAwQ/AAIIDgAAQG5dcStztBkA" +
		"AAAGAAAABAAAAG5vdGUJBAUAXQAAgAAAdKFOTpWwee6If//+8KAAUEsBAhQAPwACCA4AAEBuXaf0gyg9AAAANQAAAAkACQAAAAAAAAAAAIABAAAAAHBhY2suanNvblVUBQABgKT3alBLAQIUAD8AAggOAABAbl1x" +
		"K3O0GQAAAAYAAAAEAAkAAAAAAAAAAACAAWQAAABub3RlVVQFAAGApPdqUEsFBgAAAAACAAIAewAAAJ8AAAAAAA=="
	raw, offset := checkDartCompression(t, fixture, "2", "474b7dbf6a97fd5a00fa152b1724e055799c5148dac399b678acdcba89e629e8")
	binary.LittleEndian.PutUint32(raw[offset+5:], packMaxBytes+1)
	if _, err := decodePack(raw); err != errPackLimit {
		t.Fatal("excessive LZMA dictionary", err)
	}
	binary.LittleEndian.PutUint32(raw[offset+5:], packMaxBytes)
	if _, err := decodePack(raw); err != nil {
		t.Fatal("dictionary at limit on a short file", err)
	}
	for _, n := range []uint16{4, 65535} {
		binary.LittleEndian.PutUint16(raw[offset+2:], n)
		if _, err := decodePack(raw); err != errPackInvalid {
			t.Fatal("missing LZMA properties", n, err)
		}
	}
}

// Streams written without an end marker and verified in Dart ZIP members.
func TestPackCodecMarkerlessLZMA(t *testing.T) {
	for want, body := range map[string][]byte{
		"酒馆": {0, 0x74, 0xa1, 0x4e, 0x4e, 0x95, 0xb0, 0x77, 0x9b, 0xc0, 0},
		"":   {0, 0, 0, 0, 0},
	} {
		raw := append([]byte{9, 4, 5, 0, 0x5d, 0, 0x10, 0, 0}, body...)
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		root, err := z.Create(packRoot)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := root.Write([]byte(packCodecRoot)); err != nil {
			t.Fatal(err)
		}
		note, err := z.CreateRaw(&zip.FileHeader{Name: "note", Method: 14, CRC32: crc32.ChecksumIEEE([]byte(want)),
			CompressedSize64: uint64(len(raw)), UncompressedSize64: uint64(len(want))})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := note.Write(raw); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		archive := b.Bytes()
		p, err := decodePack(archive)
		if err != nil || p.files["note"] == nil || string(p.files["note"]) != want {
			t.Fatal("markerless LZMA", err)
		}
		central := bytes.LastIndex(archive, []byte("PK\x01\x02"))
		for _, pos := range []int{central + 16, central + 24, bytes.Index(archive, raw) + 9} {
			archive[pos] ^= 1
			if _, err := decodePack(archive); err != errPackInvalid {
				t.Fatal("bad LZMA CRC, size or body accepted", pos, err)
			}
			archive[pos] ^= 1
		}
	}
}

func checkDartCompression(t *testing.T, fixture, version, digest string) ([]byte, int64) {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(fixture)
	if err != nil {
		t.Fatal(err)
	}
	p, err := decodePack(raw)
	if err != nil || p.manifest["packVersion"] != version || string(p.files["note"]) != "酒馆" ||
		p.digest != digest || !bytes.Equal(p.archive, raw) {
		t.Fatal("Dart archive", p.digest, err)
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if r, err := z.File[1].Open(); err != zip.ErrAlgorithm {
		if r != nil {
			r.Close()
		}
		t.Fatal("decompressor registration leaked to other readers", err)
	}
	offset, err := z.File[1].DataOffset()
	if err != nil {
		t.Fatal(err)
	}
	second := bytes.LastIndex(raw, []byte("PK\x01\x02"))
	for _, crc := range []uint32{0, z.File[1].CRC32 ^ 1} {
		binary.LittleEndian.PutUint32(raw[second+16:], crc)
		if _, err := decodePack(raw); err != errPackInvalid {
			t.Fatal("invalid ZIP CRC", crc, err)
		}
	}
	return p.archive, offset
}

type packCodecFile struct{ name, content string }

func packCodecZIP(t *testing.T, files ...packCodecFile) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, file := range files {
		w, err := z.Create(file.name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(file.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestPackCodecDigest(t *testing.T) {
	// The Dart gameplay_pack_limits_test.dart vector includes an unlisted file.
	asset := make([]byte, 65537)
	asset[len(asset)-1] = 255
	manifest := "\uFEFF" + packCodecRoot + "\n"
	files := []packCodecFile{{"资源.bin", string(asset)}, {packRoot, manifest}, {"a/empty", ""}, {"a/", ""}}
	for range 2 {
		p, err := decodePack(packCodecZIP(t, files...))
		if err != nil || len(p.files) != 3 || p.manifestRaw != manifest ||
			p.digest != "3c687a22d7626eb7877968dec615cea7b0a75d4f74c98a586f2fb5eea835b729" {
			t.Fatal("raw manifest and unlisted content", p.digest, err)
		}
		slices.Reverse(files)
	}
}

func TestPackCodecLimits(t *testing.T) {
	files := []packCodecFile{{packRoot, packCodecRoot}}
	for i := range packMaxEntries {
		files = append(files, packCodecFile{fmt.Sprintf("d%d/", i), ""})
	}
	if _, err := decodePack(packCodecZIP(t, files[:packMaxEntries]...)); err != nil {
		t.Fatal(err)
	}
	if _, err := decodePack(packCodecZIP(t, files...)); err != errPackLimit {
		t.Fatal("directory count", err)
	}
	// Tamper with the central directory only. The first entry cannot be
	// inflated at the declared size, so an aggregate error proves preflight.
	raw := packCodecZIP(t, packCodecFile{packRoot, packCodecRoot}, packCodecFile{"blob", "abc"})
	first := bytes.Index(raw, []byte("PK\x01\x02"))
	second := bytes.LastIndex(raw, []byte("PK\x01\x02"))
	for _, tc := range []struct {
		manifest, blob uint32
		want           error
	}{
		{packMaxBytes + 1, 0, errPackLimit},
		{packMaxBytes / 2, packMaxBytes/2 + 1, errPackLimit},
		{uint32(len(packCodecRoot)), 1, errPackInvalid},
		{uint32(len(packCodecRoot)), 4, errPackInvalid},
	} {
		binary.LittleEndian.PutUint32(raw[first+24:], tc.manifest)
		binary.LittleEndian.PutUint32(raw[second+24:], tc.blob)
		if _, err := decodePack(raw); err != tc.want {
			t.Fatal("unexpected size error", tc, err)
		}
	}
	manifest := storyJSON([]byte(packCodecRoot)).(storyObject)
	assets := map[string][]byte{}
	block := make([]byte, 1<<20)
	for i := range 128 {
		assets[fmt.Sprint(i)] = block
	}
	if _, err := encodePack(manifest, assets); err != errPackLimit {
		t.Fatal("manifest not counted", err)
	}
	for i := range packMaxEntries {
		assets[fmt.Sprint(i)] = nil
	}
	if _, err := encodePack(manifest, assets); err != errPackLimit {
		t.Fatal("root entry not counted", err)
	}
}

func TestPackCodecPaths(t *testing.T) {
	root := packCodecFile{packRoot, packCodecRoot}
	manifest := storyJSON([]byte(packCodecRoot)).(storyObject)
	for _, name := range []string{packRoot, "../x", "a/./x", ".", "/home", "a//b", "a\\b", "x\x00y", "C:x", "file:stream", "\uFEFFpack.json"} {
		if _, err := decodePack(packCodecZIP(t, root, packCodecFile{name, ""})); err != errPackInvalid {
			t.Errorf("import accepted %q", name)
		}
		if _, err := encodePack(manifest, map[string][]byte{name: nil}); err != errPackInvalid {
			t.Errorf("export accepted %q", name)
		}
	}
	if _, err := encodePack(manifest, map[string][]byte{"\uFEFFfile": nil}); err != errPackInvalid {
		t.Fatal("export accepted a lossy file name")
	}
	for _, name := range []string{"a/", "same"} {
		if _, err := decodePack(packCodecZIP(t, root, packCodecFile{name, ""}, packCodecFile{name, ""})); err != errPackInvalid {
			t.Fatal("duplicate ZIP member", name, err)
		}
	}
	raw := packCodecZIP(t, root, packCodecFile{"a", "b"})
	second := bytes.LastIndex(raw, []byte("PK\x01\x02"))
	binary.LittleEndian.PutUint32(raw[second+38:], 0xa1ff<<16)
	if _, err := decodePack(raw); err != errPackInvalid {
		t.Fatal("symbolic link without Unix creator", err)
	}
	binary.LittleEndian.PutUint32(raw[second+38:], 0)
	raw[second+16] ^= 1
	if _, err := decodePack(raw); err != errPackInvalid {
		t.Fatal("bad CRC", err)
	}
}

func TestPackCodecZIPNames(t *testing.T) {
	f := &zip.File{FileHeader: zip.FileHeader{Name: "caf\x82"}}
	if packEntryName(f) != "café" {
		t.Fatal("CP437 fallback")
	}
	extra := binary.LittleEndian.AppendUint32([]byte{1}, crc32.ChecksumIEEE([]byte(f.Name)))
	extra = append(extra, "../x"...)
	f.Extra = append(binary.LittleEndian.AppendUint16([]byte{0x75, 0x70}, uint16(len(extra))), extra...)
	if packPath(packEntryName(f)) {
		t.Fatal("unsafe Unicode Path override")
	}
	f.Extra[5] ^= 1
	if packEntryName(f) != "café" {
		t.Fatal("unverified Unicode Path override")
	}
}
