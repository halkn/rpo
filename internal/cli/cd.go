package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/halkn/rpo/internal/layout"
	"github.com/halkn/rpo/internal/selector"
)

// cmdCd prints the path of one clone. Changing directory is left to the shell
// function from `rpo init`, since a child process cannot do it.
func cmdCd(ctx context.Context, args []string, env Env) error {
	const u = "usage: rpo cd [<query>]"
	p, ok, err := parseOrUsage(env, "rpo cd", u, args, nil)
	if !ok {
		return err
	}
	query, given, err := p.operand("rpo cd", "query")
	if err != nil {
		return err
	}
	if given && query == "" {
		return &usageError{usage: u + "\n"}
	}
	root := env.root()
	rels, err := layout.List(root, "")
	if err != nil {
		return err
	}
	var rel string
	if given {
		rel, err = oneClone(rels, query)
	} else {
		rel, err = pickClone(ctx, env, rels, u)
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(env.Stdout, filepath.Join(root, rel))
	// The function captures stdout, so a terminal there means it is not loaded
	// and nothing is about to change directory.
	if env.StdoutIsTerminal() {
		fmt.Fprintln(env.Stderr, `rpo cd: only printed the path; to change directory, add to ~/.bashrc: eval "$(rpo init bash)"`)
	}
	return nil
}

// oneClone resolves query to the only clone it can mean.
func oneClone(rels []string, query string) (string, error) {
	found := matchClones(rels, query)
	switch len(found) {
	case 0:
		return "", fmt.Errorf("rpo cd: no clone matches %q", query)
	case 1:
		return found[0], nil
	default:
		return "", fmt.Errorf("rpo cd: %q matches %d clones:\n  %s", query, len(found), strings.Join(found, "\n  "))
	}
}

// matchClones returns the clones of the first rule that matches any: the query
// is the clone's trailing path elements, the same ignoring case, or a part of
// its path. Without that order, a repository whose name is contained in
// another's could not be named.
func matchClones(rels []string, query string) []string {
	query = strings.TrimRight(query, "/")
	if query == "" {
		return nil
	}
	lower := strings.ToLower(query)
	rules := []func(rel string) bool{
		func(rel string) bool { return strings.HasSuffix("/"+rel, "/"+query) },
		func(rel string) bool { return strings.HasSuffix("/"+strings.ToLower(rel), "/"+lower) },
		func(rel string) bool { return strings.Contains(strings.ToLower(rel), lower) },
	}
	for _, match := range rules {
		var found []string
		for _, rel := range rels {
			if match(rel) {
				found = append(found, rel)
			}
		}
		if len(found) > 0 {
			return found
		}
	}
	return nil
}

func pickClone(ctx context.Context, env Env, rels []string, u string) (string, error) {
	tty, err := env.Terminal()
	if err != nil {
		return "", err
	}
	if tty == nil {
		return "", &usageError{usage: u + "\n"}
	}
	defer func() { _ = tty.Close() }()
	if len(rels) == 0 {
		return "", fmt.Errorf("rpo cd: no clones under %s", env.root())
	}

	its := make([]selector.Item, len(rels))
	for i, rel := range rels {
		_, path, _ := strings.Cut(rel, "/")
		its[i] = selector.Item{Source: "local", Key: rel, Match: path}
	}
	updates := make(chan selector.Update)
	close(updates)
	chosen, err := selector.Run(ctx, tty, tty, selector.Options{Action: "cd"}, its, nil, updates)
	if errors.Is(err, selector.ErrCanceled) {
		return "", &exitError{code: exitCanceled}
	}
	if err != nil {
		return "", err
	}
	return chosen[0], nil
}
