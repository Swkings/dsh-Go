package workshop

import (
	"bytes"
	"encoding/hex"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
)

// Theme previews display the pack's colors only. Never accidentally publish a
// user's desktop, chat text, or another file already called preview.png.
func (p *pack) publicPreview(downscale bool) (string, error) {
	var b []byte
	if p.entry.Kind == "pet" {
		if !downscale {
			name := str(list(obj(p.manifest["states"])["idle"])[0])
			a := obj(obj(p.manifest["animations"])[name])
			if num(a["frameW"]) > 512 || num(a["frameH"]) > 512 {
				return "", errors.New("workshop_preview_unsupported")
			}
		}
		out, err := p.cover()
		return str(out["image"]), err
	}
	if p.assets["preview.png"] != nil {
		return "", errors.New("workshop_preview_unsupported")
	}
	palette := obj(p.manifest["palette"])
	canvas := image.NewNRGBA(image.Rect(0, 0, 384, 256))
	for i, mode := range []string{"light", "dark"} {
		tokens := obj(palette[mode])
		paint := func(slot, fallback string, x, y, w, h int) {
			value := str(tokens[slot])
			if value == "" {
				value = fallback
			}
			rgb, _ := hex.DecodeString(value[len(value)-6:])
			x += i * 192
			draw.Draw(canvas, image.Rect(x, y, x+w, y+h), image.NewUniform(color.NRGBA{R: rgb[0], G: rgb[1], B: rgb[2], A: 255}), image.Point{}, draw.Src)
		}
		bg, fg, accent := "#f6f8ff", "#263248", str(palette["seed"])
		if i == 1 {
			bg, fg = "#151a24", "#eceef2"
			if dark := str(palette["seedDark"]); dark != "" {
				accent = dark
			}
		}
		if accent == "" {
			accent = "#4361cf"
		}
		paint("surface", bg, 0, 0, 192, 256)
		paint("primary", accent, 16, 22, 28, 7)
		paint("onSurface", fg, 16, 55, 108, 8)
		paint("onSurfaceVariant", fg, 16, 72, 78, 5)
		paint("userBubble", accent, 76, 105, 100, 34)
		paint("onUserBubble", "#ffffff", 90, 120, 60, 4)
		paint("onSurface", fg, 16, 169, 122, 6)
		paint("onSurfaceVariant", fg, 16, 183, 68, 5)
		paint("outlineVariant", "#91a0b0", 16, 219, 120, 4)
		paint("sendButton", accent, 150, 208, 26, 26)
	}
	var buf bytes.Buffer
	if png.Encode(&buf, canvas) != nil {
		return "", badPack
	}
	b = buf.Bytes()
	p.assets["preview.png"] = b
	return str(previewData(b)["image"]), nil
}
