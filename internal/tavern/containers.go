package tavern

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"io"
	"io/fs"
	"strings"
	"unicode/utf8"
)

var pngMagic = []byte("\x89PNG\r\n\x1a\n")

func format(raw []byte) string {
	switch {
	case bytes.HasPrefix(raw, pngMagic):
		return "png"
	case bytes.HasPrefix(raw, []byte("PK\x03\x04")):
		return "charx"
	default:
		return "json"
	}
}

func cardJSON(raw []byte) ([]byte, error) {
	var err error
	switch format(raw) {
	case "png":
		raw, err = pngCard(raw, nil)
	case "charx":
		raw, err = charx(raw, nil)
	}
	if err != nil || !utf8.Valid(raw) {
		return nil, errCard
	}
	return bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")), nil
}

// Extract the preferred payload, or replace it without re-encoding the image.
// A damaged first ccv3 must not silently downgrade to a stale chara block.
func pngCard(raw, replacement []byte) ([]byte, error) {
	var v3, v2 []byte
	var output bytes.Buffer
	if replacement != nil {
		output.Write(pngMagic)
	}
	for p := raw[len(pngMagic):]; len(p) >= 12; {
		n := int(binary.BigEndian.Uint32(p[:4]))
		if n < 0 || n > len(p)-12 || crc32.ChecksumIEEE(p[4:8+n]) != binary.BigEndian.Uint32(p[8+n:12+n]) {
			return nil, errCard
		}
		metadata := false
		switch string(p[4:8]) {
		case "tEXt":
			name, text, found := bytes.Cut(p[8:8+n], []byte{0})
			if found {
				switch strings.ToLower(string(name)) {
				case "ccv3":
					metadata = true
					if v3 == nil {
						v3 = text
					}
				case "chara":
					metadata = true
					if v2 == nil {
						v2 = text
					}
				}
			}
		case "IEND":
			if replacement != nil {
				v2, v3, err := pngPayloads(replacement)
				if err != nil {
					return nil, err
				}
				writeText(&output, "chara", v2)
				writeText(&output, "ccv3", v3)
				output.Write(p[:n+12])
				return output.Bytes(), nil
			}
			if v3 == nil {
				v3 = v2
			}
			return base64.StdEncoding.DecodeString(string(v3))
		}
		if replacement != nil && !metadata {
			output.Write(p[:n+12])
		}
		p = p[12+n:]
	}
	return nil, errCard
}

func writeText(out *bytes.Buffer, name string, value []byte) {
	data := []byte("tEXt" + name + "\x00" + base64.StdEncoding.EncodeToString(value))
	out.Write(binary.BigEndian.AppendUint32(nil, uint32(len(data)-4)))
	out.Write(data)
	out.Write(binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE(data)))
}

// Keep unknown resources compressed in their original container. No archive
// path is ever extracted to the filesystem or interpreted as a network URL.
func charx(raw, replacement []byte) ([]byte, error) {
	reader, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, errCard
	}
	var data []byte
	var output bytes.Buffer
	archive := zip.NewWriter(&output)
	seen := make(map[string]bool)
	for _, file := range reader.File {
		name := strings.TrimSuffix(file.Name, "/")
		if name == "." || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\x00") || seen[file.Name] ||
			file.Mode()&fs.ModeSymlink != 0 {
			return nil, errCard
		}
		seen[file.Name] = true
		if file.Name == "card.json" {
			src, err := file.Open()
			if err != nil {
				return nil, errCard
			}
			data, err = io.ReadAll(src)
			src.Close()
			if err != nil {
				return nil, errCard
			}
			if replacement != nil {
				dest, err := archive.Create(file.Name)
				if err != nil {
					return nil, err
				}
				if _, err = dest.Write(replacement); err != nil {
					return nil, err
				}
			}
		} else if replacement != nil {
			if err = archive.Copy(file); err != nil {
				return nil, err
			}
		}
	}
	if len(data) == 0 {
		return nil, errCard
	}
	if replacement == nil {
		return data, nil
	}
	if err = archive.Close(); err != nil {
		return nil, err
	}
	return output.Bytes(), nil
}
