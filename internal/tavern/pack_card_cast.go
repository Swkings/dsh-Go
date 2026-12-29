package tavern

import "strings"

// Dart composes cast as one field. Local ids belong to that declaration,
// never to the copies the user may have edited on their shelf.
func (p *cardExportPlan) projectCast(owner composedPack, ref PackRef, active map[string]composedPack) error {
	ids := map[string]bool{}
	if owner.bindingID != "" {
		members, ok := p.own["cast"].([]any)
		if !ok {
			return errPackCardUnsupported
		}
		for _, value := range members {
			member, _ := value.(storyObject)
			id, _ := member["id"].(string)
			if id == "" || ids[id] {
				return errPackCardUnsupported
			}
			if err := portableCast(member); err != nil {
				return err
			}
			ids[id] = true
		}
	}
	// composePacks checked the receipts in the same read transaction. A
	// resource or another pack can reuse a member id without being its source.
	for _, row := range active {
		for id, adopted := range row.cast {
			if !adopted.FromManifest || adopted.Ref != ref || !ids[id] {
				return errPackCardUnsupported
			}
		}
	}
	if len(ids) != 0 {
		p.resources = append(p.resources, cardExportResource{PackCardOffer: PackCardOffer{
			ID: legacyID("pack-card-cast", owner.bindingID), Kind: "cast", Scope: owner.scope.Kind,
			Required: true, Entries: len(ids),
		}})
	}
	return nil
}

// A member carries its own embedded book and prompt settings. resolveImages
// requires explicit pack references before any member image can travel.
func portableCast(member storyObject) error {
	for key, value := range member {
		switch key {
		case "id", "card":
		case "name":
			if _, ok := value.(string); !ok {
				return errPackCardUnsupported
			}
		case "sprites":
			if _, ok := value.(string); value != nil && !ok {
				return errPackCardMedia
			}
		default:
			return errPackCardUnsupported
		}
	}
	card, _ := member["card"].(storyObject)
	name, _ := card["name"].(string)
	if strings.TrimSpace(name) == "" {
		return errPackCardUnsupported
	}
	for key, value := range card {
		switch key {
		case "name", "nickname", "description", "personality", "scenario", "first_mes", "mes_example",
			"system_prompt", "post_history_instructions", "creator_notes", "creator", "character_version":
			if _, ok := value.(string); !ok {
				return errPackCardUnsupported
			}
		case "tags", "alternate_greetings", "group_only_greetings", "source":
			list, ok := value.([]any)
			if !ok {
				return errPackCardUnsupported
			}
			for _, item := range list {
				if _, ok := item.(string); !ok {
					return errPackCardUnsupported
				}
			}
		case "creation_date", "modification_date":
			if !storyNumber(value) {
				return errPackCardUnsupported
			}
		case "creator_notes_multilingual":
			notes, ok := value.(storyObject)
			if !ok {
				return errPackCardUnsupported
			}
			for _, note := range notes {
				if _, ok := note.(string); !ok {
					return errPackCardUnsupported
				}
			}
		case "extensions":
			if !portableCastFields(value, castExtension) {
				return errPackCardUnsupported
			}
		case "character_book":
			if !portableCastBook(value) {
				return errPackCardUnsupported
			}
		case "assets":
			if err := portableCastAssets(value); err != nil {
				return err
			}
		default:
			return errPackCardUnsupported
		}
	}
	return nil
}

func portableCastAssets(value any) error {
	assets, ok := value.([]any)
	if !ok {
		return errPackCardMedia
	}
	for _, item := range assets {
		asset, ok := item.(storyObject)
		if !ok {
			return errPackCardMedia
		}
		for field, v := range asset {
			switch field {
			case "uri":
				if v == nil {
					continue
				}
			case "name", "type", "ext":
			default:
				return errPackCardUnsupported
			}
			if _, ok := v.(string); !ok {
				return errPackCardMedia
			}
		}
	}
	return nil
}
