package tavern

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
)

type packResources struct {
	books   []worldBook
	sources map[[2]string]packWorldSource
	packRegexBatch
}

type packRegexFile struct {
	raw           []byte
	checks        []storyObject
	local, stable map[string]string
}

type packRegexBatch struct {
	files    []packRegexFile
	regex    []regexRule
	regexIDs []string
	issues   []string
}

type packWorldSource struct {
	bindingID, installedPackID, packVersion string
	resourceLocalID, entryLocalID           string
	onceEpoch                               int
}

// The caller selects the active binding and the actor's roles. Group members
// may contribute world books even when only the speaker contributes regex.
func resolvePackResources(scope PackScope, binding PackBinding, pack decodedPack, inspection storyObject, wantBooks, wantRegex bool) (packResources, error) {
	var result packResources
	ids := map[[2]string]map[string]string{}
	for _, source := range binding.SourceMap {
		key := [2]string{source.Kind, source.ResourceLocalID}
		if ids[key] == nil {
			ids[key] = map[string]string{}
		}
		ids[key][source.EntryLocalID] = source.StableID
	}
	saved := map[string]storyObject{}
	for _, row := range packRows(inspection["resources"]) {
		id, _ := row["localId"].(string)
		saved[id] = row
	}
	books := map[string]bool{}
	result.sources = map[[2]string]packWorldSource{}
	for _, resource := range packRows(pack.manifest["resources"]) {
		kind := resource["kind"].(string)
		if !(wantBooks && kind == "lorebook" || wantRegex && kind == "regex") {
			continue
		}
		id := resource["localId"].(string)
		raw := pack.files[resource["path"].(string)]
		stable := ids[[2]string{kind, id}]
		local := map[string]string{}
		for _, entry := range packRows(resource["entries"]) {
			local[entry["pointer"].(string)] = entry["localId"].(string)
		}
		if kind == "regex" {
			result.files = append(result.files, packRegexFile{raw, packRows(saved[id]["regexDiagnostics"]), local, stable})
			continue
		}

		book, pointers, err := packWorldBook(raw)
		if err != nil || stable[""] == "" || books[stable[""]] {
			return packResources{}, errPackInvalid
		}
		book.id, book.stName, book.source = stable[""], stable[""], scope.Kind
		books[book.id] = true
		for i, pointer := range pointers {
			entryID := local[pointer]
			uid := stable[entryID]
			key := [2]string{book.id, uid}
			if _, duplicate := result.sources[key]; entryID == "" || uid == "" || duplicate {
				return packResources{}, errPackInvalid
			}
			// Never overwrite the original uid or field order in raw: both
			// participate in ST's timer key and hash.
			book.Entries[i].uid = uid
			result.sources[key] = packWorldSource{
				bindingID: binding.BindingID, installedPackID: binding.PackRef.InstalledPackID,
				packVersion: binding.PackRef.PackVersion, onceEpoch: binding.OnceEpoch,
				resourceLocalID: id, entryLocalID: entryID,
			}
		}
		result.books = append(result.books, book)
	}
	return result, nil
}

// Capture all member books, but interpret a character's rules only when
// that character is actually used for a message, greeting or display.
func (r *packRegexBatch) resolveRegex() error {
	for _, f := range r.files {
		if err := r.addRegex(f.raw, f.checks, f.local, f.stable); err != nil {
			return err
		}
	}
	r.files = nil
	return nil
}

func (r *packRegexBatch) addRegex(raw []byte, checks []storyObject, local, stable map[string]string) error {
	var doc any
	if json.Unmarshal(bytes.TrimPrefix(raw, []byte("\uFEFF")), &doc) != nil {
		return errPackInvalid
	}
	items, list := doc.([]any)
	if !list {
		if _, ok := doc.(storyObject); !ok {
			return errPackInvalid
		}
		items = []any{doc}
	}
	// Non-object list positions also have a saved diagnostic. Filtering
	// them before indexing would apply another rule's compatibility result.
	if len(checks) != len(items) {
		return errPackInvalid
	}
	for i, item := range items {
		row, ok := item.(storyObject)
		if !ok {
			r.issue("invalid-rule")
			continue
		}
		// A singleton uses the resource id even with an explicit "" pointer.
		entryID := ""
		if list {
			entryID = local["/"+strconv.Itoa(i)]
			if entryID == "" {
				return errPackInvalid
			}
		}
		id := stable[entryID]
		if id == "" || slices.Contains(r.regexIDs, id) {
			return errPackInvalid
		}
		check := checks[i]
		if check["status"] == "incompatible" || check["status"] == "skipped" {
			code, _ := check["code"].(string)
			r.issue(code)
			continue
		}
		row["id"] = id
		rule := regexRows([]any{row})[0]
		switch {
		case rule.Disabled:
			r.issue("disabled-rule")
		case rule.Invalid:
			r.issue("invalid-script")
		case rule.Pattern == "":
			r.issue("invalid-pattern")
		case len(rule.Placement) == 0:
			r.issue("missing-placement")
		case len(r.regex) >= regexMaxRules:
			r.issue("rule-limit")
		default:
			// A saved Dart-compatible expression can use constructs RE2
			// cannot run. Dynamic patterns must wait for macro expansion.
			if rule.Substitute == 0 {
				if re, _ := compileRegex(rule.Pattern); re == nil {
					r.issue("incompatible-pattern")
					continue
				}
			}
			r.regex = append(r.regex, rule)
			r.regexIDs = append(r.regexIDs, id)
		}
	}
	return nil
}

func (r *packRegexBatch) issue(code string) {
	if code != "" && !slices.Contains(r.issues, code) {
		r.issues = append(r.issues, code)
	}
}
