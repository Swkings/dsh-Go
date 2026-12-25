package desktop

import "github.com/Swkings/dsh-Go/internal/tavern"

func (s *Service) TavernPersonas() (tavern.PersonaLibrary, error) {
	return s.tavern.Personas()
}

func (s *Service) TavernSavePersona(p tavern.Persona) (tavern.Persona, error) {
	return s.tavern.SavePersona(p)
}

func (s *Service) TavernDeletePersona(id string) error {
	return s.tavern.DeletePersona(id)
}

func (s *Service) TavernSetDefaultPersona(id string) error {
	return s.tavern.SetDefaultPersona(id)
}
