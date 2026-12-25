package tavern

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type PersonaLibrary struct {
	Personas         []Persona `json:"personas"`
	DefaultPersonaID string    `json:"defaultPersonaId"`
}

func readPersona(dir, id string) (Persona, error) {
	if !idPattern.MatchString(id) {
		return Persona{}, errPersona
	}
	b, err := os.ReadFile(filepath.Join(dir, id+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return Persona{}, errPersona
	}
	if err != nil {
		return Persona{}, err
	}
	var p Persona
	if json.Unmarshal(b, &p) != nil || p.ID != id {
		return Persona{}, errPersona
	}
	return p, nil
}

func defaultPersonaID(dir string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, "default"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !idPattern.Match(data) {
		return "", errPersona
	}
	return string(data), nil
}

// Called with l.mu held so the opening greeting and the chat snapshot agree.
func (l *Library) defaultPersona() (Persona, error) {
	root, err := l.root()
	if err != nil {
		return Persona{}, err
	}
	dir := filepath.Join(root, "personas")
	id, err := defaultPersonaID(dir)
	if err != nil || id == "" {
		return Persona{}, err
	}
	return readPersona(dir, id)
}

func (l *Library) Personas() (PersonaLibrary, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	root, err := l.root()
	if err != nil {
		return PersonaLibrary{}, err
	}
	return listPersonas(root)
}

func listPersonas(root string) (PersonaLibrary, error) {
	dir := filepath.Join(root, "personas")
	out := PersonaLibrary{Personas: []Persona{}}
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return PersonaLibrary{}, err
	}
	out.DefaultPersonaID, err = defaultPersonaID(dir)
	if err != nil {
		return PersonaLibrary{}, err
	}
	for _, file := range files {
		id, ok := strings.CutSuffix(file.Name(), ".json")
		if !ok || !idPattern.MatchString(id) {
			continue
		}
		p, err := readPersona(dir, id)
		if err != nil {
			return PersonaLibrary{}, err
		}
		out.Personas = append(out.Personas, p)
	}
	slices.SortStableFunc(out.Personas, func(a, b Persona) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (l *Library) SavePersona(p Persona) (Persona, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if p.DescriptionPosition == 1 {
		p.DescriptionPosition = 0
	}
	root, err := l.root()
	if err != nil {
		return Persona{}, err
	}
	dir := filepath.Join(root, "personas")
	if p.ID == "" {
		p.ID = rand.Text()
		if err := os.MkdirAll(dir, 0700); err != nil {
			return Persona{}, err
		}
	} else if _, err := readPersona(dir, p.ID); err != nil {
		return Persona{}, err
	}
	if err := save(filepath.Join(dir, p.ID+".json"), encoded(p)); err != nil {
		return Persona{}, err
	}
	return p, nil
}

func (l *Library) SetDefaultPersona(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	root, err := l.root()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, "personas")
	path := filepath.Join(dir, "default")
	if id == "" {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if _, err := readPersona(dir, id); err != nil {
		return err
	}
	return save(path, []byte(id))
}

func (l *Library) DeletePersona(id string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	root, err := l.root()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, "personas")
	if _, err := readPersona(dir, id); err != nil {
		return err
	}
	current, err := defaultPersonaID(dir)
	if err != nil {
		return err
	}
	if current == id {
		if err := os.Remove(filepath.Join(dir, "default")); err != nil {
			return err
		}
	}
	return os.Remove(filepath.Join(dir, id+".json"))
}
