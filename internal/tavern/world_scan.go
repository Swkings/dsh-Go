package tavern

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
)

type worldSettings struct {
	Depth           int     `json:"world_info_depth"`
	Budget          float64 `json:"world_info_budget"`
	BudgetCap       int     `json:"world_info_budget_cap"`
	IncludeNames    bool    `json:"world_info_include_names"`
	Recursive       bool    `json:"world_info_recursive"`
	CaseSensitive   bool    `json:"world_info_case_sensitive"`
	MatchWholeWords bool    `json:"world_info_match_whole_words"`
	GroupScoring    bool    `json:"world_info_use_group_scoring"`
	Strategy        int     `json:"world_info_character_strategy"`
	MinActivations  int     `json:"world_info_min_activations"`
	MinDepthMax     int     `json:"world_info_min_activations_depth_max"`
	MaxSteps        int     `json:"world_info_max_recursion_steps"`
}

func defaultWorldSettings() worldSettings {
	return worldSettings{Depth: 2, Budget: 25, IncludeNames: true, Strategy: 1}
}

type worldMessage struct{ Text, Speaker string }
type worldInput struct {
	Settings                                                       worldSettings
	Messages                                                       []worldMessage
	Metadata                                                       worldState
	MaxContext, AssistantCount                                     int
	PersonaDescription, CharacterDescription, CharacterPersonality string
	CharacterDepthPrompt, Scenario, CreatorNotes                   string
	CharacterName, Trigger                                         string
	CharacterTags, ScanInjections                                  []string
	DryRun                                                         bool
	prefetch                                                       map[DirectorReference]bool
	packSources                                                    map[[2]string]packWorldSource
	packRuntime                                                    json.RawMessage
	tokens                                                         func(string) int
	expand                                                         func(string) string
	random                                                         func() float64
}

type worldItem struct {
	worldEntry
	bookID, timerKey, legacyMemoryKey           string
	hash                                        int64
	level                                       float64
	caseSensitive, wholeWords, groupScoring     bool
	sticky, cooldown, delayed, failed, external bool
	directives                                  worldDirectives
	pack                                        *packWorldEntry
}

func worldOrder(a, b *worldItem) int { return cmp.Compare(b.Order, a.Order) }
func enabled(value *bool, fallback bool) bool {
	if value != nil {
		return *value
	}
	return fallback
}

type worldRow struct {
	*worldEntry
	book   *worldBook
	bookID string
}

func (row worldRow) identity() [2]string { return [2]string{row.bookID, row.uid} }

// The director sees the same deduplicated books and strategy order as
// generation, without evaluating directives, macros or timer state.
func worldExecutionEntries(books []worldBook, strategy int) []worldRow {
	groups := map[string][]worldRow{}
	seen := map[string]bool{}
	for _, source := range worldSources {
		for i, book := range books {
			id := cmp.Or(book.id, strconv.Itoa(i))
			if cmp.Or(book.source, "global") != source || seen[id] {
				continue
			}
			seen[id] = true
			for j := range book.Entries {
				groups[source] = append(groups[source], worldRow{&book.Entries[j], &books[i], id})
			}
		}
	}
	ordered := func(items []worldRow) []worldRow {
		slices.SortStableFunc(items, func(a, b worldRow) int { return cmp.Compare(b.Order, a.Order) })
		return items
	}
	first := append(ordered(groups["chat"]), ordered(groups["persona"])...)
	character := append(groups["character"], groups["memory"]...)
	global := groups["global"]
	switch strategy {
	case 1:
		first = append(append(first, ordered(character)...), ordered(global)...)
	case 2:
		first = append(append(first, ordered(global)...), ordered(character)...)
	default:
		first = append(first, ordered(append(global, character...))...)
	}
	return first
}

func (in *worldInput) items(ctx context.Context, books []worldBook) ([]*worldItem, error) {
	rows := worldExecutionEntries(books, in.Settings.Strategy)
	var counts map[[2]string]int
	if len(in.prefetch) != 0 {
		counts = directorCounts(rows)
	}
	items := make([]*worldItem, 0, len(rows))
	for _, row := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		world := cmp.Or(row.book.stName, row.bookID)
		if raw := row.raw.values["world"]; raw != nil {
			world = worldID(raw)
		}
		e := &worldItem{worldEntry: *row.worldEntry, bookID: row.bookID, timerKey: world + "." + worldID(row.raw.values["uid"]),
			hash: row.hash(world), caseSensitive: enabled(row.CaseSensitive, in.Settings.CaseSensitive),
			wholeWords:   enabled(row.MatchWholeWords, in.Settings.MatchWholeWords),
			groupScoring: enabled(row.UseGroupScoring, in.Settings.GroupScoring),
			external:     in.prefetch[row.directorReference()] && counts[row.identity()] == 1,
		}
		if row.book.directorMemory {
			// New timers are portable. Keep private row and chat IDs off the wire.
			e.legacyMemoryKey = e.timerKey
			e.timerKey = legacyID("director-memory", e.timerKey)
		}
		if source, ok := in.packSources[row.identity()]; ok {
			e.pack = &packWorldEntry{source: source}
		}
		e.level, _ = row.DelayUntilRecursion.(float64)
		if row.DelayUntilRecursion == true {
			e.level = 1
		}
		e.parseDirectives(in)
		items = append(items, e)
	}
	return items, nil
}

type worldResult struct {
	hits           []*worldItem
	budget, rounds int
	overflow       bool
	state          worldState
}

type scanPhase int

const (
	stopScan scanPhase = iota
	firstScan
	recursion
	expandDepth
)

type worldScan struct {
	*worldInput
	phase              scanPhase
	depth              int
	level              float64
	history, recursive []string
	cache              map[[2]int]string
}

func (s *worldScan) text(e *worldItem) string {
	depth := s.depth
	if e.ScanDepth != nil {
		depth = *e.ScanDepth
	}
	if depth <= 0 {
		return ""
	}
	depth = min(depth, len(s.history))
	fields := [...]string{s.PersonaDescription, s.CharacterDescription, s.CharacterPersonality, s.CharacterDepthPrompt, s.Scenario, s.CreatorNotes}
	flags := 0
	for i, on := range [...]bool{e.MatchPersonaDescription, e.MatchCharacterDescription, e.MatchCharacterPersonality, e.MatchCharacterDepthPrompt, e.MatchScenario, e.MatchCreatorNotes} {
		if on && fields[i] != "" {
			flags |= 1 << i
		}
	}
	key := [2]int{depth, flags}
	if text, ok := s.cache[key]; ok {
		return text
	}
	const separator = "\n\x01"
	var data strings.Builder
	data.WriteByte(1)
	data.WriteString(strings.Join(s.history[:depth], separator))
	for i, value := range fields {
		if flags&(1<<i) != 0 {
			data.WriteString(separator)
			data.WriteString(value)
		}
	}
	for _, injection := range s.ScanInjections {
		if injection != "" {
			data.WriteString(separator)
			data.WriteString(injection)
		}
	}
	if s.phase != expandDepth {
		for _, value := range s.recursive {
			data.WriteString(separator)
			data.WriteString(value)
		}
	}
	s.cache[key] = data.String()
	return data.String()
}

func (in *worldInput) evaluate(ctx context.Context, books []worldBook) (worldResult, error) {
	options := in.Settings
	result := worldResult{budget: int(math.Floor(options.Budget*float64(in.MaxContext)/100 + 0.5))}
	if result.budget == 0 {
		result.budget = 1
	}
	if options.BudgetCap > 0 {
		result.budget = min(result.budget, options.BudgetCap)
	}
	items, err := in.items(ctx, books)
	if err != nil {
		return result, err
	}
	timers := in.timers(items)
	s := worldScan{worldInput: in, phase: firstScan, depth: max(0, options.Depth)}
	for i := len(in.Messages) - 1; i >= max(0, len(in.Messages)-1000); i-- {
		m := in.Messages[i]
		text := m.Text
		if options.IncludeNames {
			text = m.Speaker + ": " + text
		}
		if text != "" {
			for len(s.history) < len(in.Messages)-1-i {
				s.history = append(s.history, "")
			}
			s.history = append(s.history, trimWorldSpace(text))
		}
	}
	var levels []float64
	for _, item := range items {
		if item.level != 0 {
			levels = append(levels, item.level)
		}
	}
	slices.Sort(levels)
	levels = slices.Compact(levels)
	if len(levels) > 0 {
		s.level, levels = levels[0], levels[1:]
	}
	activated := map[[2]string]int{}
	previous := ""
	for len(items) > 0 && s.phase != stopScan && (options.MaxSteps == 0 || result.rounds < options.MaxSteps) {
		result.rounds++
		s.cache = map[[2]int]string{}
		var sticky, candidates []*worldItem
		for _, item := range items {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			if activated[[2]string{item.bookID, item.uid}] != 0 || !s.matches(item, timers) {
				continue
			}
			if item.sticky {
				sticky = append(sticky, item)
			} else {
				candidates = append(candidates, item)
			}
		}
		candidates = s.filterGroups(append(sticky, candidates...), result.hits)
		prior := in.tokens(previous)
		var added strings.Builder
		var recurse []string
		for _, e := range candidates {
			if err := ctx.Err(); err != nil {
				return result, err
			}
			if !result.overflow || e.IgnoreBudget {
				if e.UseProbability && e.Probability != 100 && !e.sticky && in.random()*100 > e.Probability {
					e.failed = true
					continue
				}
				e.Content = in.expand(e.Content)
				added.WriteString(e.Content)
				added.WriteByte('\n')
				if !e.IgnoreBudget && prior+in.tokens(added.String()) >= result.budget {
					result.overflow = true
				} else {
					key := [2]string{e.bookID, e.uid}
					if i := activated[key]; i > 0 {
						result.hits[i-1] = e
					} else {
						result.hits = append(result.hits, e)
						activated[key] = len(result.hits)
					}
				}
			}
			// Even entries skipped for budget feed a forced delayed pass.
			if !e.PreventRecursion {
				recurse = append(recurse, e.Content)
			}
		}
		switch {
		case options.Recursive && !result.overflow && (len(recurse) > 0 || s.phase == expandDepth && len(s.recursive) > 0):
			s.phase = recursion
		case !result.overflow && options.MinActivations > len(activated) && s.depth <= len(in.Messages) && (options.MinDepthMax <= 0 || s.depth <= options.MinDepthMax):
			s.depth++
			s.phase = expandDepth
		case len(levels) > 0:
			s.phase = recursion
			s.level, levels = levels[0], levels[1:]
		default:
			s.phase = stopScan
		}
		if text := strings.Join(recurse, "\n"); s.phase != stopScan && text != "" {
			s.recursive = append(s.recursive, text)
			previous = text + "\n" + previous
		}
	}
	result.state = timers.finish(result.hits, in.DryRun)
	return result, nil
}
