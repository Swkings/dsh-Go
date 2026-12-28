package tavern

import (
	"bytes"
	"encoding/binary"
	"image/jpeg"
	"image/png"
)

// Assets are copied byte for byte. Avoid carrying character-card text,
// location data, comments, thumbnails or an appended file into a new pack.
func plainDraftImage(data []byte) string {
	r := bytes.NewReader(data)
	switch {
	case bytes.HasPrefix(data, pngMagic):
		for p := data[len(pngMagic):]; len(p) != 0; {
			if len(p) < 12 {
				return ""
			}
			n := int(binary.BigEndian.Uint32(p))
			if n < 0 || n > len(p)-12 {
				return ""
			}
			switch string(p[4:8]) {
			case "IHDR", "IDAT", "PLTE", "tRNS":
			case "IEND":
				if len(p) != 12 {
					return ""
				}
			case "sRGB", "gAMA", "cHRM", "pHYs":
				if n != map[string]int{"sRGB": 1, "gAMA": 4, "cHRM": 32, "pHYs": 9}[string(p[4:8])] {
					return ""
				}
			default:
				return ""
			}
			p = p[n+12:]
		}
		cfg, err := png.DecodeConfig(r)
		if err == nil && cfg.Height > 0 && cfg.Width <= packMaxBytes/8/cfg.Height {
			r.Reset(data)
			if _, err := png.Decode(r); err == nil {
				return "png"
			}
		}
	case bytes.HasPrefix(data, []byte{0xff, 0xd8}):
		// An FF byte in compressed image data is escaped as FF 00. Allow
		// only the fixed JFIF APP0 header without a thumbnail.
		for i := 2; i+1 < len(data); i++ {
			if data[i] != 0xff {
				continue
			}
			marker := data[i+1]
			switch {
			case marker == 0xe0:
				if i != 2 || len(data) < i+18 || !bytes.HasPrefix(data[i+2:], []byte("\x00\x10JFIF\x00")) ||
					data[i+16] != 0 || data[i+17] != 0 {
					return ""
				}
			case marker >= 0xe1 && marker <= 0xef, marker == 0xfe, marker == 0xd9 && i+2 != len(data):
				return ""
			}
		}
		cfg, err := jpeg.DecodeConfig(r)
		if err == nil && cfg.Height > 0 && cfg.Width <= packMaxBytes/8/cfg.Height {
			r.Reset(data)
			if _, err := jpeg.Decode(r); err == nil {
				return "jpg"
			}
		}
	}
	return ""
}
