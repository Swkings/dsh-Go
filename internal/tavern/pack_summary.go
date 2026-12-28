package tavern

import (
	"slices"
	"strings"
)

func packRows(value any) []storyObject {
	items, _ := value.([]any)
	return stateRows(items)
}

// Both Dart and Go retain the inspection taken on install. Forward only
// codes and display metadata, not the manifest, scripts or private values.
func packCodes(codes []string, rows any) []string {
	for _, issue := range packRows(rows) {
		code := publicPackCode(issue["code"])
		if code != "" && !slices.Contains(codes, code) {
			codes = append(codes, code)
		}
	}
	return codes
}

func (v *PackVersion) describe() {
	v.Cast = packMembers(v.Manifest)
	v.Name, _ = v.Manifest["name"].(string)
	if strings.TrimSpace(v.Name) == "" {
		v.Name = v.ExternalPackID
	}
	ext, _ := v.Inspection["dshgo"].(storyObject)
	v.Issues = packCodes([]string{}, ext["issues"])
	byID := map[string][]string{}
	for _, row := range packRows(v.Inspection["resources"]) {
		id, _ := row["localId"].(string)
		codes := packCodes([]string{}, row["issues"])
		for _, report := range packRows(row["reports"]) {
			inner, _ := report["report"].(storyObject)
			codes = packCodes(codes, inner["findings"])
		}
		for _, diag := range packRows(row["regexDiagnostics"]) {
			if diag["status"] == "incompatible" {
				codes = packCodes(codes, []any{diag})
			}
		}
		byID[id] = codes
	}
	v.Resources = []PackResource{}
	for _, row := range packRows(v.Manifest["resources"]) {
		id, _ := row["localId"].(string)
		path, _ := row["path"].(string)
		kind, _ := row["kind"].(string)
		v.Resources = append(v.Resources, PackResource{
			LocalID: id, Kind: kind, Path: path, Entries: len(packRows(row["entries"])), Issues: append([]string{}, byID[id]...),
		})
	}
}
