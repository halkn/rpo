package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/halkn/rpo/internal/remote"
	"github.com/halkn/rpo/internal/selector"
)

var now = time.Now

// exitCanceled is what fzf returns when it is left without a choice, so a
// caller written for fzf treats a canceled picker the same way.
const exitCanceled = 130

func items(repos []remote.Repo) []selector.Item {
	out := make([]selector.Item, len(repos))
	for i, r := range repos {
		var detail []string
		if r.Private {
			detail = append(detail, "private")
		} else {
			detail = append(detail, "public")
		}
		if !r.PushedAt.IsZero() {
			detail = append(detail, "pushed "+r.PushedAt.Local().Format("2006-01-02"))
		}
		if r.Description != "" {
			detail = append(detail, r.Description)
		}
		out[i] = selector.Item{Source: r.Source, Key: r.Rel(), Match: r.Path, Detail: strings.Join(detail, " · ")}
	}
	return out
}

// getInteractive is `get` with no spec: pick from the repositories that have
// no clone yet, clone each one chosen, and print a path per line.
func getInteractive(ctx context.Context, env Env, u string) error {
	tty, err := env.Terminal()
	if err != nil {
		return err
	}
	if tty == nil {
		return &usageError{usage: u + "\n"}
	}
	defer func() { _ = tty.Close() }()

	srcs, err := sources(env, "")
	if err != nil {
		return err
	}
	root := env.root()
	cachePath := remote.CachePath(env.Getenv, env.Home)
	cache := remote.LoadCache(cachePath)
	missing := func(repos []remote.Repo) []remote.Repo {
		return remote.Missing(remote.Visible(repos, false), root)
	}

	// The picker opens on the cache at once; each source's fresh listing
	// replaces its part as it arrives.
	fetchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		mu      sync.Mutex
		byKey   = map[string]remote.Repo{}
		results []remote.Result
	)
	remember := func(repos []remote.Repo) {
		mu.Lock()
		defer mu.Unlock()
		for _, r := range repos {
			byKey[r.Rel()] = r
		}
	}
	initial := missing(cache.Repos())
	remember(initial)
	pending := make([]string, len(srcs))
	for i, s := range srcs {
		pending[i] = s.Name
	}

	updates := make(chan selector.Update)
	fetched := make(chan struct{})
	go func() {
		defer close(fetched)
		defer close(updates)
		for r := range remote.FetchAll(fetchCtx, srcs) {
			// A fetch cut short because the choice was already made is not
			// a failure worth reporting.
			if fetchCtx.Err() != nil {
				continue
			}
			mu.Lock()
			results = append(results, r)
			mu.Unlock()
			m := missing(r.Repos)
			remember(m)
			u := selector.Update{Source: r.Source, Items: items(m), Err: r.Err}
			if r.Err != nil && r.Repos == nil {
				u.Items = nil
			}
			select {
			case updates <- u:
			case <-fetchCtx.Done():
			}
		}
	}()

	chosen, _, runErr := selector.Run(ctx, tty, tty, items(initial), pending, updates)
	cancel()
	<-fetched

	var errs []error
	for _, r := range results {
		cache.Record(r, now())
		if r.Err != nil {
			errs = append(errs, r.Err)
		}
	}
	if err := cache.Save(cachePath); err != nil {
		fmt.Fprintf(env.Stderr, "rpo get: could not write the cache: %v\n", err)
	}
	for _, e := range errs {
		fmt.Fprintln(env.Stderr, e)
	}
	if errors.Is(runErr, selector.ErrCanceled) {
		return &exitError{code: exitCanceled, err: errors.New("")}
	}
	if runErr != nil {
		return runErr
	}

	var failed []error
	for _, key := range chosen {
		mu.Lock()
		r, ok := byKey[key]
		mu.Unlock()
		if !ok {
			continue
		}
		dir, err := clone(env, r.Location(), false)
		if err != nil {
			failed = append(failed, fmt.Errorf("rpo get: %s: %w", key, err))
			continue
		}
		fmt.Fprintln(env.Stdout, dir)
	}
	return errors.Join(failed...)
}
