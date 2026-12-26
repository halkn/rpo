package selector

import (
	"slices"
	"testing"
)

func items(source string, keys ...string) []Item {
	var out []Item
	for _, k := range keys {
		out = append(out, Item{Source: source, Key: k})
	}
	return out
}

func keys(its []Item) []string {
	var out []string
	for _, it := range its {
		out = append(out, it.Key)
	}
	return out
}

func TestSourcesMergeInKeyOrder(t *testing.T) {
	s := NewState()
	s.SetSource("github", items("github", "github.com/h/b", "github.com/h/a"))
	s.SetSource("azure", items("azure", "dev.azure.com/o/p/r"))
	want := []string{"dev.azure.com/o/p/r", "github.com/h/a", "github.com/h/b"}
	if got := keys(s.Matches()); !slices.Equal(got, want) {
		t.Errorf("Matches = %q", got)
	}
}

func TestQueryFilters(t *testing.T) {
	s := NewState()
	s.SetSource("github", items("github", "github.com/h/dotfiles", "github.com/h/rpo", "github.com/h/git-fz"))
	s.SetQuery("dtf")
	if got := keys(s.Matches()); !slices.Equal(got, []string{"github.com/h/dotfiles"}) {
		t.Errorf("Matches = %q", got)
	}
	s.SetQuery("zzz")
	if _, ok := s.Current(); ok || s.Chosen() != nil {
		t.Error("an empty match list must choose nothing")
	}
}

func TestChosenIsMarkedOrCurrent(t *testing.T) {
	s := NewState()
	s.SetSource("github", items("github", "a/1", "a/2", "a/3"))
	s.Move(1)
	if got := s.Chosen(); !slices.Equal(got, []string{"a/2"}) {
		t.Errorf("Chosen (cursor) = %q", got)
	}
	s.Toggle()
	s.Move(1)
	s.Toggle()
	s.Move(-5)
	if got := s.Chosen(); !slices.Equal(got, []string{"a/2", "a/3"}) {
		t.Errorf("Chosen (marked) = %q", got)
	}
	s.Toggle() // a/1 on
	s.Toggle() // and off again
	if s.SelectedCount() != 2 {
		t.Errorf("SelectedCount = %d", s.SelectedCount())
	}
}

// A refresh arriving while the list is in use keeps the cursor on its item
// and drops marks on items that are gone.
func TestRefreshKeepsCursorAndMarks(t *testing.T) {
	s := NewState()
	s.SetSource("github", items("github", "a/2", "a/3"))
	s.Toggle() // a/2
	s.Move(1)
	s.Toggle() // a/3
	s.SetSource("github", items("github", "a/1", "a/3", "a/4"))
	if it, _ := s.Current(); it.Key != "a/3" {
		t.Errorf("cursor on %q", it.Key)
	}
	if s.SelectedCount() != 1 || !s.IsSelected("a/3") {
		t.Errorf("only the mark on a/3 should survive: %d marked, a/3 marked = %t", s.SelectedCount(), s.IsSelected("a/3"))
	}
}

// The host every item shares must not decide the ranking.
func TestQueryMatchesThePathNotTheHost(t *testing.T) {
	s := NewState()
	s.SetSource("github", []Item{
		{Key: "github.com/h/alpha"},
		{Key: "github.com/h/gamma"},
	})
	s.SetQuery("ga")
	if got := keys(s.Matches()); !slices.Equal(got, []string{"github.com/h/gamma"}) {
		t.Errorf("Matches = %q", got)
	}
}
