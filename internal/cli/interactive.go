package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/halkn/rpo/internal/remote"
	"github.com/halkn/rpo/internal/selector"
)

var now = time.Now

// exitCanceled is what fzf returns when it is left without a choice, so a
// caller written for fzf treats a canceled picker the same way. It is also what
// a shell reports for a command that Ctrl-C ended.
const exitCanceled = 130

// pickerTerminal is the terminal to draw the picker on. With none there is
// nothing to pick on, and the command's usage is the error.
func pickerTerminal(env Env, p parsed) (*os.File, error) {
	tty, err := env.Terminal()
	if err != nil {
		return nil, err
	}
	if tty == nil {
		return nil, p.misuse(nil)
	}
	return tty, nil
}

// pick runs the picker, giving a canceled one its exit status.
func pick(ctx context.Context, tty *os.File, opts selector.Options, initial []selector.Item, pending []string, updates <-chan selector.Update) ([]string, error) {
	chosen, err := selector.Run(ctx, tty, tty, opts, initial, pending, updates)
	if errors.Is(err, selector.ErrCanceled) {
		return nil, &exitError{code: exitCanceled}
	}
	return chosen, err
}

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
		out[i] = selector.Item{Source: r.Source, Key: r.Rel(), Detail: strings.Join(detail, " · ")}
	}
	return out
}

// getInteractive is `get` with no spec: pick from the repositories that have
// no clone yet, clone each one chosen, and print a path per line.
func getInteractive(ctx context.Context, env Env, p parsed) error {
	tty, err := pickerTerminal(env, p)
	if err != nil {
		return err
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
	// Written by the fetching goroutine and read only after fetched closes.
	byKey := map[string]remote.Repo{}
	var results []remote.Result
	remember := func(repos []remote.Repo) {
		for _, r := range repos {
			byKey[r.Rel()] = r
		}
	}
	pending := make([]string, len(srcs))
	for i, s := range srcs {
		pending[i] = s.Name
	}
	initial := missing(cache.Repos(pending))
	remember(initial)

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
			results = append(results, r)
			m := missing(r.Repos)
			remember(m)
			u := selector.Update{Source: r.Source, Items: items(m), Err: r.Err}
			select {
			case updates <- u:
			case <-fetchCtx.Done():
			}
		}
	}()

	chosen, runErr := pick(ctx, tty, selector.Options{Action: "clone", Multi: true}, items(initial), pending, updates)
	cancel()
	<-fetched

	if err := recordResults(env, "rpo get", cache, cachePath, results); err != nil {
		fmt.Fprintln(env.Stderr, err)
	}
	if runErr != nil {
		return runErr
	}

	var repos []remote.Repo
	for _, key := range chosen {
		if r, ok := byKey[key]; ok {
			repos = append(repos, r)
		}
	}
	return cloneAll(ctx, env, repos)
}

// cloneAll clones each of repos, printing a path per line. A failure does not
// stop the rest, but Ctrl-C does.
func cloneAll(ctx context.Context, env Env, repos []remote.Repo) error {
	var failed []error
	interrupted := func() error {
		return &exitError{code: exitCanceled, err: errors.Join(append(failed, errors.New("rpo get: interrupted"))...)}
	}
	for _, r := range repos {
		if ctx.Err() != nil {
			return interrupted()
		}
		dir, err := clone(env, r.Location(), false)
		if err != nil {
			// The signal reaches git too, which can be gone before ctx is
			// canceled.
			ee, ok := errors.AsType[*exitError](err)
			if ctx.Err() != nil || (ok && ee.code == exitCanceled) {
				return interrupted()
			}
			failed = append(failed, fmt.Errorf("rpo get: %s: %w", r.Rel(), err))
			continue
		}
		fmt.Fprintln(env.Stdout, dir)
	}
	return errors.Join(failed...)
}
