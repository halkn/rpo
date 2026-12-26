package cli

import (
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

	initScripts       = map[string]string{"bash": initBash}
	completionScripts = map[string]string{"bash": completionBash}
)

// cmdScript is `init` and `completion`: print the script for the named shell.
func cmdScript(args []string, env Env, name string, scripts map[string]string) error {
	cmd := "rpo " + name
	u := "usage: " + cmd + " " + strings.Join(slices.Sorted(maps.Keys(scripts)), "|")
	p, ok, err := parseOrUsage(env, cmd, u, args, nil)
	if !ok {
		return err
	}
	shell, given, err := p.operand(cmd, "shell")
	if err != nil {
		return err
	}
	if !given {
		return &usageError{usage: u + "\n"}
	}
	script, ok := scripts[shell]
	if !ok {
		return &usageError{err: fmt.Errorf("%s: unsupported shell: %q", cmd, shell), usage: u + "\n"}
	}
	fmt.Fprint(env.Stdout, script)
	return nil
}

// completeCommand is what the completion script calls. It is left out of the
// usage: its output is for the script, not for people.
const completeCommand = "__complete"

type completion struct {
	name  string
	flags []flag
	// operand lists what the command's operand can be, or is nil when there is
	// nothing to offer.
	operand func(env Env, words []string) []string
}

var completions = []completion{
	{name: "root"},
	{name: "list", flags: listFlags, operand: cloneNames},
	{name: "remote", flags: remoteFlags},
	{name: "get", flags: getFlags, operand: getNames},
	{name: "cd", operand: cloneNames},
	{name: "create", flags: createFlags},
	{name: "setup", flags: setupFlags, operand: setupNames},
	{name: "init", operand: shells(initScripts)},
	{name: "completion", operand: shells(completionScripts)},
}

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
		for _, c := range completions {
			all = append(all, c.name)
		}
		return withPrefix(all, cur)
	}
	i := slices.IndexFunc(completions, func(c completion) bool { return c.name == before[0] })
	if i < 0 {
		return nil
	}
	c, words := completions[i], before[1:]
	switch {
	case len(words) > 0 && words[len(words)-1] == "--source" && c.name == "remote":
		all = []string{remote.Azure, remote.GitHub}
	case strings.HasPrefix(cur, "-"):
		for _, f := range c.flags {
			all = append(all, "--"+f.long)
		}
		all = append(all, "--help")
	case c.operand != nil && !slices.ContainsFunc(words, func(w string) bool { return !strings.HasPrefix(w, "-") }):
		all = c.operand(env, words)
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

func shells(scripts map[string]string) func(Env, []string) []string {
	return func(Env, []string) []string { return slices.Sorted(maps.Keys(scripts)) }
}

func clones(env Env) []string {
	rels, err := layout.List(env.root(), "")
	if err != nil {
		return nil
	}
	return rels
}

// cloneNames is each clone by every run of trailing elements that names it
// alone, so whatever is completed is something `cd` accepts.
func cloneNames(env Env, _ []string) []string {
	count := map[string]int{}
	for _, rel := range clones(env) {
		for name, ok := rel, true; ok; _, name, ok = strings.Cut(name, "/") {
			count[name]++
		}
	}
	var out []string
	for name, n := range count {
		if n == 1 {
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
