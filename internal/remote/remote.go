// Package remote is the caller's repositories on the hosting services, the
// cache that lets the selector open before they arrive, and which of them have
// no clone yet.
package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/halkn/rpo/internal/azure"
	"github.com/halkn/rpo/internal/github"
	"github.com/halkn/rpo/internal/layout"
)

type Repo struct {
	Source      string    `json:"source"`
	Host        string    `json:"host"`
	Path        string    `json:"path"`
	CloneURL    string    `json:"clone_url"`
	Description string    `json:"description,omitempty"`
	Private     bool      `json:"private"`
	Archived    bool      `json:"archived,omitempty"`
	Fork        bool      `json:"fork,omitempty"`
	PushedAt    time.Time `json:"pushed_at,omitzero"`
}

func (r Repo) Location() layout.Location {
	return layout.Location{Host: r.Host, Path: r.Path, CloneURL: r.CloneURL}
}

func (r Repo) Rel() string { return r.Location().Rel() }

// A Source lists one service's repositories.
type Source struct {
	Name  string
	Fetch func(context.Context) ([]Repo, error)
}

const (
	GitHub = "github"
	Azure  = "azure"
)

// fromCloneURL takes the layout's host and path from the URL the service
// returned, rather than assembling them from names, so that the clone lands
// exactly where `get <url>` would put it.
func fromCloneURL(source, cloneURL string) (Repo, error) {
	loc, err := layout.Parse(cloneURL)
	if err != nil {
		return Repo{}, err
	}
	return Repo{Source: source, Host: loc.Host, Path: loc.Path, CloneURL: cloneURL}, nil
}

func GitHubSource(client func() (*github.Client, error)) Source {
	return Source{Name: GitHub, Fetch: func(ctx context.Context) ([]Repo, error) {
		c, err := client()
		if err != nil {
			return nil, err
		}
		list, err := c.OwnedRepos(ctx)
		if err != nil {
			return nil, err
		}
		repos := make([]Repo, 0, len(list))
		var errs []error
		for _, g := range list {
			r, err := fromCloneURL(GitHub, g.CloneURL)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			r.Description, r.Private, r.Archived, r.Fork, r.PushedAt = g.Description, g.Private, g.Archived, g.Fork, g.PushedAt
			repos = append(repos, r)
		}
		return repos, errors.Join(errs...)
	}}
}

func AzureSource() Source {
	return Source{Name: Azure, Fetch: func(ctx context.Context) ([]Repo, error) {
		list, err := azure.List(ctx)
		if err != nil {
			err = fmt.Errorf("azure: %w", err)
		}
		repos := make([]Repo, 0, len(list))
		errs := []error{err}
		for _, a := range list {
			r, err := fromCloneURL(Azure, a.RemoteURL)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			r.Private = a.Project.Visibility != "public"
			repos = append(repos, r)
		}
		return repos, errors.Join(errs...)
	}}
}

// Visible drops archived repositories and forks unless all is set: neither is
// usually something to start work in.
func Visible(repos []Repo, all bool) []Repo {
	if all {
		return repos
	}
	var out []Repo
	for _, r := range repos {
		if !r.Archived && !r.Fork {
			out = append(out, r)
		}
	}
	return out
}

// Missing keeps the repositories with no clone under root. Decided on the file
// system each time and never cached, and by the directory the repository would
// land in (layout.Finder) rather than by comparing the two listings.
func Missing(repos []Repo, root string) []Repo {
	var out []Repo
	finder := layout.NewFinder(root)
	for _, r := range repos {
		if _, ok := finder.Find(r.Location()); !ok {
			out = append(out, r)
		}
	}
	return out
}

func Sort(repos []Repo) {
	sort.SliceStable(repos, func(i, j int) bool { return repos[i].Rel() < repos[j].Rel() })
}

// Cache holds the last successful listing of each source.
type Cache struct {
	Version int              `json:"version"`
	Sources map[string]Entry `json:"sources"`
}

type Entry struct {
	FetchedAt time.Time `json:"fetched_at"`
	Repos     []Repo    `json:"repos"`
}

const cacheVersion = 1

func CachePath(getenv func(string) string, home string) string {
	dir := getenv("XDG_CACHE_HOME")
	if dir == "" {
		dir = filepath.Join(home, ".cache")
	}
	return filepath.Join(dir, "rpo", "remote.json")
}

// LoadCache treats a missing, unreadable or outdated cache as empty: it only
// ever speeds up the selector, and the listing that follows replaces it.
func LoadCache(path string) Cache {
	c := Cache{Version: cacheVersion, Sources: map[string]Entry{}}
	b, err := os.ReadFile(path)
	if err != nil {
		return c
	}
	var read Cache
	if json.Unmarshal(b, &read) != nil || read.Version != cacheVersion || read.Sources == nil {
		return c
	}
	return read
}

// Save writes through a temporary file and a rename, so a reader never sees a
// half-written cache.
func (c Cache) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".remote-*.json")
	if err != nil {
		return err
	}
	// Gone already after a successful rename.
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Repos is the cached repositories of sources, in source order. A source left
// out is not being fetched, so nothing would replace its stale entries.
func (c Cache) Repos(sources []string) []Repo {
	var out []Repo
	for _, n := range slices.Sorted(maps.Keys(c.Sources)) {
		if slices.Contains(sources, n) {
			out = append(out, c.Sources[n].Repos...)
		}
	}
	return out
}

// Result is one source's answer.
type Result struct {
	Source string
	Repos  []Repo
	Err    error
}

// FetchAll asks every source at once and sends each answer as it arrives;
// the channel closes after the last.
func FetchAll(ctx context.Context, sources []Source) <-chan Result {
	ch := make(chan Result, len(sources))
	var wg sync.WaitGroup
	for _, s := range sources {
		wg.Go(func() {
			repos, err := s.Fetch(ctx)
			ch <- Result{Source: s.Name, Repos: repos, Err: err}
		})
	}
	go func() {
		wg.Wait()
		close(ch)
	}()
	return ch
}

// Record keeps a source's answer in the cache only when it is complete, so a
// partial failure never shrinks what the selector shows next time.
func (c *Cache) Record(r Result, now time.Time) {
	if r.Err == nil {
		c.Sources[r.Source] = Entry{FetchedAt: now, Repos: r.Repos}
	}
}
