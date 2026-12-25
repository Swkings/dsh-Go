package tavern

import (
	"cmp"
	"slices"
	"strings"
)

type worldDepth struct {
	Depth   int      `json:"depth"`
	Role    int      `json:"role"`
	Entries []string `json:"entries"`
}

type worldSections struct {
	positions [7][]string
	depths    []worldDepth
	outlets   map[string][]string
}

func (result worldResult) sections() worldSections {
	out := worldSections{depths: []worldDepth{}, outlets: map[string][]string{}}
	for i := range out.positions {
		out.positions[i] = []string{}
	}
	depths := map[[2]int]int{}
	hits := slices.Clone(result.hits)
	slices.SortStableFunc(hits, worldOrder)
	for _, hit := range hits {
		if hit.Content == "" {
			continue
		}
		switch hit.Position {
		case 0, 1, 2, 3, 5, 6:
			out.positions[hit.Position] = append(out.positions[hit.Position], hit.Content)
		case 4:
			key := [2]int{hit.Depth, hit.Role}
			index, ok := depths[key]
			if !ok {
				index = len(out.depths)
				depths[key] = index
				out.depths = append(out.depths, worldDepth{Depth: hit.Depth, Role: hit.Role})
			}
			out.depths[index].Entries = append(out.depths[index].Entries, hit.Content)
		case 7:
			if hit.OutletName != "" {
				out.outlets[hit.OutletName] = append(out.outlets[hit.OutletName], hit.Content)
			}
		}
	}
	for _, entries := range out.positions {
		slices.Reverse(entries)
	}
	for _, group := range out.depths {
		slices.Reverse(group.Entries)
	}
	return out
}

func (out worldSections) insert(messages []Message, history int) []Message {
	var lines []string
	for _, index := range []int{0, 5, -1, 1, 2, 3, 6} {
		if index < 0 {
			lines = append(lines, messages[0].Content)
		} else {
			lines = append(lines, out.positions[index]...)
		}
	}
	messages[0].Content = strings.Join(lines, "\n")
	// Insert from the newest history position back. Multiple roles at the
	// same depth share the original offset, even with a post-history prompt.
	slices.SortStableFunc(out.depths, func(a, b worldDepth) int { return cmp.Compare(a.Depth, b.Depth) })
	for i := 0; i < len(out.depths); {
		end := i + 1
		for end < len(out.depths) && out.depths[end].Depth == out.depths[i].Depth {
			end++
		}
		index := 1 + max(0, history-max(0, out.depths[i].Depth))
		for j := end - 1; j >= i; j-- {
			group := out.depths[j]
			role := "system"
			switch group.Role {
			case 1:
				role = "user"
			case 2:
				role = "assistant"
			}
			messages = slices.Insert(messages, index, Message{role, strings.Join(group.Entries, "\n")})
		}
		i = end
	}
	return messages
}
