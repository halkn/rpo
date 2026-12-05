package remote

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func rels(repos []Repo) []string {
	var out []string
	for _, r := range repos {
		out = append(out, r.Rel())
	}
	return out
}

func TestMissingIsDecidedByTheCloneDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "github.com/halkn/have/.git"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A directory without .git is an interrupted clone, not a clone.
	if err := os.MkdirAll(filepath.Join(root, "github.com/halkn/half"), 0o755); err != nil {
		t.Fatal(err)
	}
	var repos []Repo
	for _, u := range []string{
		"https://github.com/halkn/have.git",
		// The same repository in another case is not missing.
		"https://github.com/Halkn/HAVE.git",
		"https://github.com/halkn/half.git",
		"https://github.com/halkn/new.git",
		"https://org@dev.azure.com/org/p/_git/r",
	} {
		r, err := fromCloneURL(GitHub, u)
		if err != nil {
			t.Fatal(err)
		}
		repos = append(repos, r)
	}
	got := rels(Missing(repos, root))
	want := []string{"github.com/halkn/half", "github.com/halkn/new", "dev.azure.com/org/p/r"}
	if !slices.Equal(got, want) {
		t.Errorf("Missing = %q", got)
	}
}

func TestVisible(t *testing.T) {
	repos := []Repo{{Path: "a/keep"}, {Path: "a/arch", Archived: true}, {Path: "a/fork", Fork: true}}
	if got := len(Visible(repos, false)); got != 1 {
		t.Errorf("Visible(false) kept %d", got)
	}
	if got := len(Visible(repos, true)); got != 3 {
		t.Errorf("Visible(true) kept %d", got)
	}
}

func TestCacheRoundTripAndPartialFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rpo", "remote.json")
	c := LoadCache(path)
	now := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	c.Record(Result{Source: GitHub, Repos: []Repo{{Host: "github.com", Path: "halkn/a"}}}, now)
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	c = LoadCache(path)
	// A failed listing must not shrink what the cache holds.
	c.Record(Result{Source: GitHub, Repos: nil, Err: errors.New("boom")}, now)
	if got := rels(c.Repos([]string{GitHub})); !slices.Equal(got, []string{"github.com/halkn/a"}) {
		t.Errorf("Repos = %q", got)
	}
}

// A source no longer asked (az uninstalled) would otherwise keep offering
// its stale repositories, with no fresh listing to replace them.
func TestCacheReposOfTheGivenSourcesOnly(t *testing.T) {
	c := LoadCache(filepath.Join(t.TempDir(), "remote.json"))
	now := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	c.Record(Result{Source: GitHub, Repos: []Repo{{Host: "github.com", Path: "halkn/a"}}}, now)
	c.Record(Result{Source: Azure, Repos: []Repo{{Host: "dev.azure.com", Path: "org/p/b"}}}, now)
	if got := rels(c.Repos([]string{GitHub})); !slices.Equal(got, []string{"github.com/halkn/a"}) {
		t.Errorf("Repos = %q", got)
	}
}

func TestLoadCacheIgnoresGarbage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "remote.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := LoadCache(path).Repos([]string{GitHub}); got != nil {
		t.Errorf("Repos = %v", got)
	}
}

func TestFetchAllReportsEachSource(t *testing.T) {
	sources := []Source{
		{Name: "ok", Fetch: func(context.Context) ([]Repo, error) { return []Repo{{}}, nil }},
		{Name: "bad", Fetch: func(context.Context) ([]Repo, error) { return nil, errors.New("down") }},
	}
	got := map[string]error{}
	for r := range FetchAll(context.Background(), sources) {
		got[r.Source] = r.Err
	}
	if len(got) != 2 || got["ok"] != nil || got["bad"] == nil || got["bad"].Error() != "down" {
		t.Errorf("results = %v", got)
	}
}
