// Package selector is the picker `get` opens with no argument. The filtering
// and selection live in State, apart from the screen, so they can be tested
// without a terminal.
package selector

import (
	"sort"

	"github.com/sahilm/fuzzy"
)

type Item struct {
	Source string
	// Key identifies the item and is what is shown.
	Key string
	// Match is what the query is matched against, when it should be narrower
	// than Key: the host prefix every item shares would otherwise match most
	// short queries.
	Match  string
	Detail string
}

func (it Item) matchText() string {
	if it.Match != "" {
		return it.Match
	}
	return it.Key
}

type State struct {
	bySource map[string][]Item
	items    []Item
	query    string
	matches  []int
	cursor   int
	selected map[string]bool
}

func NewState() *State {
	return &State{bySource: map[string][]Item{}, selected: map[string]bool{}}
}

// SetSource replaces one source's items. The cursor stays on the item it was
// on and selections survive, so a refresh arriving while the list is in use
// does not move what the user is looking at.
func (s *State) SetSource(source string, items []Item) {
	current, hadCurrent := s.Current()
	s.bySource[source] = items
	s.items = s.items[:0]
	for _, its := range s.bySource {
		s.items = append(s.items, its...)
	}
	sort.SliceStable(s.items, func(i, j int) bool { return s.items[i].Key < s.items[j].Key })
	present := map[string]bool{}
	for _, it := range s.items {
		present[it.Key] = true
	}
	for k := range s.selected {
		if !present[k] {
			delete(s.selected, k)
		}
	}
	s.refilter()
	if hadCurrent {
		for i, idx := range s.matches {
			if s.items[idx].Key == current.Key {
				s.cursor = i
			}
		}
	}
}

func (s *State) SetQuery(q string) {
	if q == s.query {
		return
	}
	s.query = q
	s.refilter()
	s.cursor = 0
}

// refilter keeps the listing order for an empty query and the matcher's rank
// otherwise.
func (s *State) refilter() {
	s.matches = s.matches[:0]
	if s.query == "" {
		for i := range s.items {
			s.matches = append(s.matches, i)
		}
	} else {
		keys := make([]string, len(s.items))
		for i, it := range s.items {
			keys[i] = it.matchText()
		}
		for _, m := range fuzzy.Find(s.query, keys) {
			s.matches = append(s.matches, m.Index)
		}
	}
	s.cursor = min(s.cursor, max(len(s.matches)-1, 0))
}

func (s *State) Move(delta int) {
	if len(s.matches) == 0 {
		return
	}
	s.cursor = min(max(s.cursor+delta, 0), len(s.matches)-1)
}

func (s *State) Toggle() {
	if it, ok := s.Current(); ok {
		if s.selected[it.Key] {
			delete(s.selected, it.Key)
		} else {
			s.selected[it.Key] = true
		}
	}
}

func (s *State) Current() (Item, bool) {
	if len(s.matches) == 0 {
		return Item{}, false
	}
	return s.items[s.matches[s.cursor]], true
}

// Chosen is the marked items in listing order, or the one under the cursor
// when nothing is marked.
func (s *State) Chosen() []string {
	var out []string
	for _, it := range s.items {
		if s.selected[it.Key] {
			out = append(out, it.Key)
		}
	}
	if len(out) == 0 {
		if it, ok := s.Current(); ok {
			out = append(out, it.Key)
		}
	}
	return out
}

func (s *State) Matches() []Item {
	out := make([]Item, len(s.matches))
	for i, idx := range s.matches {
		out[i] = s.items[idx]
	}
	return out
}

func (s *State) MatchCount() int            { return len(s.matches) }
func (s *State) Cursor() int                { return s.cursor }
func (s *State) Total() int                 { return len(s.items) }
func (s *State) IsSelected(key string) bool { return s.selected[key] }
func (s *State) SelectedCount() int         { return len(s.selected) }
