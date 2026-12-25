package workshop

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io/fs"
	"strings"
)

// Schema-1 snapshots of ThemePack.builtIns.toJson() in app/lib/themes/theme_pack.dart.
//
//go:embed themes.json
var themeJSON []byte

func (l *Library) init() error {
	if l.builtins != nil {
		return nil
	}
	b := map[string]*pack{}
	var themes []object
	if json.Unmarshal(themeJSON, &themes) != nil {
		return badPack
	}
	add := func(p *pack) error {
		archive, err := p.zip()
		if err != nil {
			return err
		}
		p.entry.SHA, p.entry.Size, p.entry.Builtin = digest(archive), len(archive), true
		b[p.entry.key()] = p
		return nil
	}
	for _, m := range themes {
		p, err := parse("theme", m, nil)
		if err != nil {
			return err
		}
		if err = add(p); err != nil {
			return err
		}
	}
	if BuiltinPets != nil {
		dirs, err := fs.ReadDir(BuiltinPets, ".")
		if err != nil {
			return storage
		}
		for _, dir := range dirs {
			if !dir.IsDir() {
				continue
			}
			read := func(name string, max int) ([]byte, error) {
				b, err := fs.ReadFile(BuiltinPets, dir.Name()+"/"+name)
				if err != nil || len(b) > max {
					return nil, badPack
				}
				return b, nil
			}
			raw, err := read("pack.json", 256<<10)
			var m object
			if err != nil || json.Unmarshal(raw, &m) != nil {
				return badPack
			}
			p, err := parse("pet", m, read)
			if err != nil {
				return err
			}
			if err = add(p); err != nil {
				return err
			}
		}
	}
	l.builtins = b
	return nil
}

func parse(kind string, m object, read reader) (*pack, error) {
	if m["schema"] != float64(1) || str(m["id"]) == "" {
		return nil, badPack
	}
	p := &pack{originalID: str(m["id"]), manifest: m, assets: map[string][]byte{}}
	var err error
	if kind == "theme" {
		err = p.theme(read)
	} else {
		err = p.pet(read)
	}
	if err != nil {
		return nil, err
	}
	m = p.manifest
	name := str(m["name"])
	if name == "" {
		name = str(m["id"])
	}
	p.entry = Entry{Kind: kind, ID: str(m["id"]), Title: map[string]string{"zh": name, "en": name}, Tags: []string{}, Preview: true,
		Author: str(m["author"]), License: str(m["license"]), Source: str(m["source"]), Description: str(m["description"])}
	for lang := range p.entry.Title {
		if s := str(obj(m["title"])[lang]); s != "" {
			p.entry.Title[lang] = s
		}
	}
	for _, tag := range list(m["tags"]) {
		p.entry.Tags = append(p.entry.Tags, str(tag))
	}
	if !validTags(p.entry.Tags) {
		return nil, badPack
	}
	return p, nil
}

func decodePNG(b []byte, limit int) (image.Image, error) {
	r := bytes.NewReader(b)
	h, err := png.DecodeConfig(r)
	if err != nil || h.Width > limit || h.Height > limit || h.Width*h.Height > 4<<20 {
		return nil, badPack
	}
	r.Reset(b)
	img, err := png.Decode(r)
	if err != nil || r.Len() != 0 {
		return nil, badPack
	}
	return img, nil
}
func previewData(b []byte) object {
	return object{"image": "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)}
}

func (l *Library) preview(ctx context.Context, dir, key, hash string) (object, error) {
	l.catalogMu.Lock()
	c := l.cached(dir)
	l.catalogMu.Unlock()
	if c == nil {
		return nil, missing
	}
	r, ok := c.entries[key]
	if !ok || r.SHA != hash || r.Picture == nil {
		return nil, missing
	}
	p := r.Picture
	b, err := l.verified(ctx, p.Path, p.SHA, p.Size)
	if err != nil {
		return nil, err
	}
	img, err := decodePNG(b, 512)
	if err != nil || img.Bounds().Dx() != p.Width || img.Bounds().Dy() != p.Height {
		return nil, badPack
	}
	return previewData(b), nil
}

func (p *pack) cover() (object, error) {
	var out *image.NRGBA
	if p.entry.Kind == "theme" {
		seed := str(obj(p.manifest["palette"])["seed"])
		if seed == "" {
			seed = "#4B67B4"
		}
		rgb, err := hex.DecodeString(seed[len(seed)-6:])
		if err != nil {
			return nil, badPack
		}
		out = image.NewNRGBA(image.Rect(0, 0, 32, 32))
		draw.Draw(out, out.Bounds(), image.NewUniform(color.NRGBA{rgb[0], rgb[1], rgb[2], 255}), image.Point{}, draw.Src)
	} else {
		name := str(list(obj(p.manifest["states"])["idle"])[0])
		a := obj(obj(p.manifest["animations"])[name])
		img, err := decodePNG(p.assets[str(a["sheet"])], 4096)
		if err != nil {
			return nil, err
		}
		w, h, cols := int(num(a["frameW"])), int(num(a["frameH"])), int(num(a["cols"]))
		i := int(num(obj(list(a["frames"])[0])["i"]))
		out = image.NewNRGBA(image.Rect(0, 0, w, h))
		draw.Draw(out, out.Bounds(), img, image.Pt((i%cols)*w, (i/cols)*h), draw.Src)
	}
	var buf bytes.Buffer
	if png.Encode(&buf, out) != nil {
		return nil, badPack
	}
	return previewData(buf.Bytes()), nil
}

func num(v any) float64 { x, _ := v.(float64); return x }

func fields(m object, keys string) object {
	out := object{}
	for _, k := range strings.Fields(keys) {
		switch m[k].(type) {
		case bool, string, float64:
			out[k] = m[k]
		}
	}
	return out
}
