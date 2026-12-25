package live2d

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"unicode/utf8"
)

func (p *packFS) readJSON(name string) (any, error) {
	data, err := fs.ReadFile(p, "character/"+name)
	if err != nil {
		if err != fs.ErrNotExist {
			return nil, err
		}
		return nil, errModel
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(data) {
		return nil, errModel
	}
	d := json.NewDecoder(bytes.NewReader(data))
	value, err := jsonValue(d, 0)
	if err != nil {
		return nil, errModel
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, errModel
	}
	return value, nil
}

// Like decodePetJson, reject duplicate decoded names before a map can
// silently discard a reference. The original nesting limit is 64.
func jsonValue(d *json.Decoder, depth int) (any, error) {
	if depth > 64 {
		return nil, errModel
	}
	token, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		out := map[string]any{}
		for d.More() {
			key, err := d.Token()
			name, ok := key.(string)
			if err != nil || !ok {
				return nil, errModel
			}
			if _, duplicate := out[name]; duplicate {
				return nil, errModel
			}
			out[name], err = jsonValue(d, depth+1)
			if err != nil {
				return nil, err
			}
		}
		_, err = d.Token()
		return out, err
	case json.Delim('['):
		out := []any{}
		for d.More() {
			v, err := jsonValue(d, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		_, err = d.Token()
		return out, err
	}
	return token, nil
}

func (p *packFS) character(ctx context.Context) error {
	value, err := p.readJSON("index.json")
	if err != nil {
		return err
	}
	index, _ := value.([]any)
	if len(index) == 0 || len(index) > maxPackFiles {
		return errModel
	}
	allowed := map[string]bool{}
	var models []string
	for _, raw := range index {
		name, ok := raw.(string)
		if !ok || !safeName(name) || allowed[name] || p.files["character/"+name].stat == nil {
			return errModel
		}
		allowed[name] = true
		if modelFile(name) {
			models = append(models, name)
		}
	}
	if len(models) == 0 {
		return errNoModel
	}
	if !allowed["character.json"] {
		return errModel
	}
	for name := range p.files {
		if entry, character := strings.CutPrefix(name, "character/"); character && entry != "index.json" && !allowed[entry] {
			delete(p.files, name)
		}
	}
	value, err = p.readJSON("character.json")
	if err != nil {
		return err
	}
	config, ok := value.(map[string]any)
	if !ok {
		return errModel
	}
	if selected := config["model"]; selected != nil {
		name, _ := selected.(string)
		if !slices.Contains(models, name) {
			return errModel
		}
	}
	text := func(key string) string {
		value, _ := config[key].(string)
		if strings.TrimSpace(value) == "" {
			return ""
		}
		return value
	}
	p.info = Pack{Name: text("name"), Author: text("author"), License: text("license"), Source: text("source")}
	refs := map[string]bool{}
	for _, name := range models {
		if ctx.Err() != nil {
			return errCancelled
		}
		if err := p.checkModel(name, refs); err != nil {
			return err
		}
	}
	for name := range refs {
		if ctx.Err() != nil {
			return errCancelled
		}
		value, err := p.readJSON(name)
		if err != nil {
			return err
		}
		if _, ok := value.(map[string]any); !ok {
			return errModel
		}
	}
	return nil
}

func (p *packFS) checkModel(name string, refs map[string]bool) error {
	data, err := p.readJSON(name)
	if err != nil {
		return err
	}
	model, _ := data.(map[string]any)
	files, _ := model["FileReferences"].(map[string]any)
	if model["Version"] != float64(3) || files == nil {
		return errModel
	}
	home, _ := path.Split(name)
	reference := func(raw any, extensions ...string) string {
		value, ok := raw.(string)
		if !ok || !safeName(value) || strings.ContainsAny(value, "%?#") {
			return ""
		}
		full := home + value
		file := p.files["character/"+full].stat
		ext := strings.ToLower(path.Ext(full))
		if file == nil || !slices.Contains(extensions, ext) {
			return ""
		}
		if ext == ".json" {
			refs[full] = true
		}
		return full
	}
	moc := reference(files["Moc"], ".moc3")
	if moc == "" {
		return errModel
	}
	file, err := p.Open("character/" + moc)
	if err != nil {
		return err
	}
	var header [5]byte
	_, err = io.ReadFull(file, header[:])
	file.Close()
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return errStorage
	}
	if err != nil || string(header[:4]) != "MOC3" {
		return errModel
	}
	if header[4] < 1 || header[4] > 6 {
		return errMoc
	}
	textures, _ := files["Textures"].([]any)
	if len(textures) == 0 || len(textures) > 64 {
		return errModel
	}
	for _, texture := range textures {
		textureName := reference(texture, ".png", ".jpg", ".jpeg", ".webp")
		if textureName == "" || p.files["character/"+textureName].stat.Size() == 0 {
			return errModel
		}
	}
	for _, key := range []string{"Physics", "Pose", "UserData", "DisplayInfo"} {
		if raw := files[key]; raw != nil && reference(raw, ".json") == "" {
			return errModel
		}
	}
	if raw := files["Expressions"]; raw != nil {
		expressions, ok := raw.([]any)
		if !ok {
			return errModel
		}
		for _, exp := range expressions {
			e, _ := exp.(map[string]any)
			if _, ok := e["Name"].(string); !ok || reference(e["File"], ".json") == "" {
				return errModel
			}
		}
	}
	if raw := files["Motions"]; raw != nil {
		groups, ok := raw.(map[string]any)
		if !ok {
			return errModel
		}
		for _, group := range groups {
			motions, ok := group.([]any)
			if !ok {
				return errModel
			}
			for _, motion := range motions {
				m, _ := motion.(map[string]any)
				if reference(m["File"], ".json") == "" {
					return errModel
				}
				if sound := m["Sound"]; sound != nil && sound != "" && reference(sound, ".wav", ".mp3") == "" {
					return errModel
				}
			}
		}
	}
	return nil
}
