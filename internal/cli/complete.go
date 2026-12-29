package cli

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/halkn/rpo/internal/github"
	"github.com/halkn/rpo/internal/layout"
	"github.com/halkn/rpo/internal/remote"
)

var (
	//go:embed shell/init.bash
	initBash string
	//go:embed shell/completion.bash
	completionBash string
	//go:embed shell/completion.zsh
	completionZsh string

	initScripts       = map[string]string{"bash": initBash}
	completionScripts = map[string]string{"bash": completionBash, "zsh": completionZsh}
)

// scriptCommand is `init` and `completion`: print the script for the named shell.
func scriptCommand(name string, scripts map[string]string) command {
	shells := slices.Sorted(maps.Keys(scripts))
	return command{
		name:     name,
		usage:    "usage: rpo " + name + " " + strings.Join(shells, "|"),
		operands: func(Env, []string) []string { return shells },
		run: func(_ context.Context, env Env, p parsed) error {
			shell, given, err := p.operand("shell")
			if err != nil {
				return err
			}
			if !given {
				return p.misuse(nil)
			}
			script, ok := scripts[shell]
			if !ok {
				return p.misuse(p.errorf("unsupported shell: %q", shell))
			}
			fmt.Fprint(env.Stdout, script)
			return nil
		},
	}
}

// completeCommand is what the completion script calls. It is left out of the
// usage: its output is for the script, not for people.
const completeCommand = "__complete"

// cmdComplete prints the candidates for the last of words, which are those
// after `rpo` up to the cursor. It runs on every Tab, so it reads only the
// file system and the cache, and stays silent when it has nothing to say.
func cmdComplete(words []string, env Env) error {
	if len(words) == 0 {
		return errors.New("rpo " + completeCommand + ": needs the word being completed")
	}
	for _, c := range candidates(words[:len(words)-1], words[len(words)-1], env) {
		fmt.Fprintln(env.Stdout, c)
	}
	return nil
}

func candidates(before []string, cur string, env Env) []string {
	var all []string
	if len(before) == 0 {
		for _, c := range commands {
			all = append(all, c.name)
		}
		return withPrefix(all, cur)
	}
	c, ok := findCommand(before[0])
	if !ok {
		return nil
	}
	words := before[1:]
	switch {
	case len(words) > 0 && words[len(words)-1] == "--source" && c.name == "remote":
		all = []string{remote.Azure, remote.GitHub}
	case strings.HasPrefix(cur, "-"):
		for _, f := range c.flags {
			all = append(all, "--"+f.long)
		}
		all = append(all, "--help")
	case c.operands != nil && !slices.ContainsFunc(words, func(w string) bool { return !strings.HasPrefix(w, "-") }):
		all = c.operands(env, words)
		// Before anything is typed, the short and the long name of the same
		// repository would only double the list.
		if cur == "" {
			all = shortest(all)
		}
	}
	return withPrefix(all, cur)
}

// withPrefix ignores case only when nothing matches as typed. Readline cuts the
// word back to what the candidates share, so offering both would take away
// characters already typed.
func withPrefix(all []string, prefix string) []string {
	var out, fold []string
	for _, s := range all {
		switch {
		case strings.HasPrefix(s, prefix):
			out = append(out, s)
		case len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix):
			fold = append(fold, s)
		}
	}
	if len(out) == 0 {
		out = fold
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// shortest drops each name that is also there without its first element. Only
// one element is taken off: an Azure DevOps <org>/<project>/<repo> can end like
// a GitHub <owner>/<repo> that is another repository.
func shortest(names []string) []string {
	have := map[string]bool{}
	for _, n := range names {
		have[n] = true
	}
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool {
		_, rest, ok := strings.Cut(n, "/")
		return ok && have[rest]
	})
}

func clones(env Env) []string {
	rels, err := layout.List(env.root())
	if err != nil {
		return nil
	}
	return rels
}

// cloneNames is each clone by every run of trailing elements that names it
// alone, so whatever is completed is something `cd` accepts.
func cloneNames(env Env, _ []string) []string {
	named := map[string][]string{}
	for _, rel := range clones(env) {
		for name, ok := rel, true; ok; _, name, ok = strings.Cut(name, "/") {
			named[name] = append(named[name], rel)
		}
	}
	var out []string
	for name, rels := range named {
		if len(layout.Distinct(env.root(), rels)) == 1 {
			out = append(out, name)
		}
	}
	return out
}

// getNames is the repositories with no clone, from the picker's cache: asking
// the services would hold up the prompt. With -u it is the clones instead.
func getNames(env Env, words []string) []string {
	if slices.ContainsFunc(words, func(w string) bool { return w == "-u" || w == "--update" }) {
		return specs(clones(env))
	}
	only := []string{remote.GitHub}
	if env.AzureAvailable() {
		only = append(only, remote.Azure)
	}
	cached := remote.LoadCache(remote.CachePath(env.Getenv, env.Home)).Repos(only)
	var rels []string
	for _, r := range remote.Missing(remote.Visible(cached, false), env.root()) {
		rels = append(rels, r.Rel())
	}
	return specs(rels)
}

// specs adds the <owner>/<repo> form, which get takes for GitHub only.
func specs(rels []string) []string {
	return append(rels, onGitHub(rels)...)
}

func setupNames(env Env, _ []string) []string { return onGitHub(clones(env)) }

func onGitHub(rels []string) []string {
	var out []string
	for _, rel := range rels {
		if path, ok := strings.CutPrefix(rel, github.Host+"/"); ok {
			out = append(out, path)
		}
	}
	return out
}
