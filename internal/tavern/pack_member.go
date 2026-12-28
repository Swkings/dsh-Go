package tavern

type PackMember struct {
	LocalID string `json:"localId"`
	Name    string `json:"name"`
}

func packCastRows(manifest storyObject) []any {
	dshgo, _ := manifest["dshgo"].(storyObject)
	cast, _ := dshgo["cast"].([]any)
	return cast
}

func packMembers(manifest storyObject) []PackMember {
	members := []PackMember{}
	for _, value := range packCastRows(manifest) {
		row, _ := value.(storyObject)
		id, ok := row["id"].(string)
		if !ok {
			continue
		}
		card, _ := row["card"].(storyObject)
		name, ok := card["name"].(string)
		if !ok {
			name, ok = row["name"].(string)
			if !ok {
				name = id
			}
		}
		members = append(members, PackMember{LocalID: id, Name: name})
	}
	return members
}

// Reject ambiguous declarations even when the first match alone is valid.
// Only the member's card data belongs in the new CCv3 document.
func packMemberCard(manifest storyObject, localID string) ([]byte, error) {
	seen := map[string]bool{}
	var selected storyObject
	for _, value := range packCastRows(manifest) {
		row, _ := value.(storyObject)
		id, _ := row["id"].(string)
		if id == "" || seen[id] {
			return nil, errPackInvalid
		}
		seen[id] = true
		if id == localID {
			selected = row
		}
	}
	if selected == nil {
		return nil, errPackMissing
	}
	raw, err := directJSON(storyObject{"spec": "chara_card_v3", "spec_version": "3.0", "data": selected["card"]})
	if err != nil {
		return nil, errPackInvalid
	}
	return []byte(raw), nil
}
