// Package cli is rpo's command line: the subcommands, what each writes to
// stdout, and its exit status.
//
// stdout carries only results (paths, names, reports) so that
// `cd "$(rpo get ...)"` and `rpo list | ...` work; progress and git's own
// chatter go to stderr. Given its arguments, no command asks anything; the
// picker opens only for `get` and `cd` with none, and only on a terminal.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/halkn/rpo/internal/fuzzy"
	"github.com/halkn/rpo/internal/github"
	"github.com/halkn/rpo/internal/layout"
	"github.com/halkn/rpo/internal/remote"
)

const usage = `usage: rpo <command> [<args>]

  root                            print $REPO_ROOT
  list [--full-path] [<query>]    the clones under it, one per line; with a
                                  <query>, those it matches as in fzf, best first
  remote [--missing] [--all] [--source github|azure]
                                  your repositories on GitHub and Azure DevOps
  get [-u] [<spec>]               clone it (with -u, update an existing one);
                                  with no <spec> on a terminal, pick from the
                                  repositories not cloned yet
  cd [<query>]                    print the path of the clone <query> names; with
                                  none on a terminal, pick one. The function
                                  from init changes directory to it
  create [--public] <name>        create it on GitHub, clone it, configure it
  setup [--dry-run] [<owner>/<repo>]
                                  apply the GitHub-side settings
  setup --print-ruleset           print the ruleset those settings install
  init bash                       print the function that makes cd change directory
  completion bash|zsh             print the completion script

A <spec> is <owner>/<repo>, <host>/<path>, a clone URL, or a bare name
resolved against your own GitHub account.

rpo --version prints the version.
`

// Env is everything rpo takes from the process, so tests can supply it.
type Env struct {
	Stdin          io.Reader
	Stdout, Stderr io.Writer
	Getenv         func(string) string
	Home           string
	// Version is what --version prints.
	Version string
	// GitHub is called only by the commands that need the API, so the ones
	// that do not still work with no login.
	GitHub func() (*github.Client, error)
	// AzureAvailable reports whether az is installed.
	AzureAvailable func() bool
	// Terminal returns the terminal to draw the picker on, or nil when stdin
	// or stderr is not one.
	Terminal func() (*os.File, error)
	// StdoutIsTerminal reports whether stdout is a terminal rather than
	// something reading the result.
	StdoutIsTerminal func() bool
}

// exitError carries a status other than 1, such as git's own.
type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string {
	if e.err == nil {
		return fmt.Sprintf("exit status %d", e.code)
	}
	return e.err.Error()
}

// usageError prints the command's usage line after the message.
type usageError struct {
	err   error
	usage string
}

func (e *usageError) Error() string { return e.err.Error() }

func Run(ctx context.Context, args []string, env Env) int {
	err := dispatch(ctx, args, env)
	if err == nil {
		return 0
	}
	if ue, ok := errors.AsType[*usageError](err); ok {
		if ue.err != nil {
			fmt.Fprintln(env.Stderr, ue.err)
		}
		fmt.Fprint(env.Stderr, ue.usage)
		return 1
	}
	if ee, ok := errors.AsType[*exitError](err); ok {
		// err rather than ee.err: what wraps it names the repository, and more
		// than one may have failed.
		if ee.err != nil {
			fmt.Fprintln(env.Stderr, err)
		}
		return ee.code
	}
	fmt.Fprintln(env.Stderr, err)
	return 1
}

// command is one subcommand. The parser, --help and the completion all read
// this, so a command is described in one place.
type command struct {
	name  string
	usage string
	flags []flag
	// operands lists what the operand can be, given the words before it, or
	// is nil when there is nothing to offer.
	operands func(env Env, words []string) []string
	run      func(ctx context.Context, env Env, p parsed) error
}

var commands = []command{
	{name: "root", usage: "usage: rpo root", run: cmdRoot},
	{
		name:     "list",
		usage:    "usage: rpo list [--full-path] [<query>]",
		flags:    []flag{{long: "full-path", short: 'p'}},
		operands: cloneNames,
		run:      cmdList,
	},
	{
		name:  "remote",
		usage: "usage: rpo remote [--missing] [--all] [--source github|azure]",
		flags: []flag{{long: "missing"}, {long: "all"}, {long: "source", takesValue: true}},
		run:   cmdRemote,
	},
	{
		name:     "get",
		usage:    "usage: rpo get [-u] [<spec>]",
		flags:    []flag{{long: "update", short: 'u'}},
		operands: getNames,
		run:      cmdGet,
	},
	{name: "cd", usage: "usage: rpo cd [<query>]", operands: cloneNames, run: cmdCd},
	{
		name:  "create",
		usage: "usage: rpo create [--public] <name>",
		flags: []flag{{long: "public"}, {long: "private"}},
		run:   cmdCreate,
	},
	{
		name:     "setup",
		usage:    "usage: rpo setup [--dry-run] [<owner>/<repo>] | rpo setup --print-ruleset",
		flags:    []flag{{long: "dry-run"}, {long: "print-ruleset"}},
		operands: setupNames,
		run:      cmdSetup,
	},
	scriptCommand("init", initScripts),
	scriptCommand("completion", completionScripts),
}

func findCommand(name string) (command, bool) {
	i := slices.IndexFunc(commands, func(c command) bool { return c.name == name })
	if i < 0 {
		return command{}, false
	}
	return commands[i], true
}

func dispatch(ctx context.Context, args []string, env Env) error {
	if len(args) == 0 {
		return &usageError{usage: usage}
	}
	name, rest := args[0], args[1:]
	switch name {
	case completeCommand:
		return cmdComplete(rest, env)
	case "-h", "--help", "help":
		fmt.Fprint(env.Stdout, usage)
		return nil
	case "--version":
		fmt.Fprintln(env.Stdout, env.Version)
		return nil
	}
	cmd, ok := findCommand(name)
	if !ok {
		return &usageError{err: fmt.Errorf("rpo: unknown subcommand: %s", layout.Redact(name)), usage: usage}
	}
	p, err := parseArgs(cmd, rest)
	if err != nil {
		return p.misuse(err)
	}
	if p.help {
		fmt.Fprintln(env.Stdout, cmd.usage)
		return nil
	}
	return cmd.run(ctx, env, p)
}

func (e Env) root() string { return layout.Root(e.Getenv, e.Home) }

func cmdRoot(_ context.Context, env Env, p parsed) error {
	if len(p.operands) > 0 {
		return p.misuse(p.errorf("takes no arguments"))
	}
	fmt.Fprintln(env.Stdout, env.root())
	return nil
}

func cmdList(_ context.Context, env Env, p parsed) error {
	query, _, err := p.operand("query")
	if err != nil {
		return err
	}
	root := env.root()
	rels, err := layout.List(root)
	if err != nil {
		return err
	}
	for _, i := range fuzzy.Rank(query, rels) {
		rel := rels[i]
		if p.has("full-path") {
			fmt.Fprintln(env.Stdout, filepath.Join(root, rel))
		} else {
			fmt.Fprintln(env.Stdout, rel)
		}
	}
	return nil
}

// qualify turns a bare name into <login>/<name>. GitHub is asked only in that
// case, so the forms that already name an owner resolve with no network.
func qualify(ctx context.Context, env Env, spec string) (string, error) {
	if layout.IsQualified(spec) {
		return spec, nil
	}
	login, err := login(ctx, env)
	if err != nil {
		return "", err
	}
	return login + "/" + spec, nil
}

func login(ctx context.Context, env Env) (string, error) {
	c, err := env.GitHub()
	if err != nil {
		return "", err
	}
	return c.Login(ctx)
}

// git runs git with its stdout sent to stderr: the path printed afterwards
// has to be the only thing on stdout.
func git(env Env, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = env.Stdin, env.Stderr, env.Stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := errors.AsType[*exec.ExitError](err); ok {
			code := ee.ExitCode()
			// ExitCode is -1 for any signal.
			if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() && ws.Signal() == syscall.SIGINT {
				code = exitCanceled
			}
			return &exitError{code: code, err: fmt.Errorf("git %s failed", args[0])}
		}
		return fmt.Errorf("git: %w", err)
	}
	return nil
}

// clone clones loc unless it is already there and returns its directory.
func clone(env Env, loc layout.Location, update bool) (string, error) {
	if dir, ok := layout.NewFinder(env.root()).Find(loc); ok {
		// -u is "update on the way past", not "fail to arrive": --ff-only
		// refuses a branch with no upstream, a diverged one and a dirty tree,
		// and none of those is a reason to withhold the path asked for.
		if update {
			if err := git(env, "-C", dir, "pull", "--ff-only"); err != nil {
				fmt.Fprintf(env.Stderr, "rpo get: could not update %s\n", dir)
			}
		}
		return dir, nil
	}
	dir := loc.Dir(env.root())
	// `--` so that no URL is ever read as an option of git clone.
	if err := git(env, "clone", "--", loc.CloneURL, dir); err != nil {
		return "", err
	}
	return dir, nil
}

func cmdGet(ctx context.Context, env Env, p parsed) error {
	spec, given, err := p.operand("repository")
	if err != nil {
		return err
	}
	if !given {
		// The picker lists repositories with no clone, so there is nothing for
		// -u to update.
		if p.has("update") {
			return p.misuse(p.errorf("-u needs a repository"))
		}
		return getInteractive(ctx, env, p)
	}
	if spec == "" {
		return p.misuse(nil)
	}
	spec, err = qualify(ctx, env, spec)
	if err != nil {
		return err
	}
	loc, err := layout.Parse(spec)
	if err != nil {
		return fmt.Errorf("rpo get: %w", err)
	}
	dir, err := clone(env, loc, p.has("update"))
	if err != nil {
		return err
	}
	fmt.Fprintln(env.Stdout, dir)
	return nil
}

func cmdCreate(ctx context.Context, env Env, p parsed) error {
	name, _, err := p.operand("name")
	if err != nil {
		return err
	}
	if name == "" {
		return p.misuse(nil)
	}
	private := p.last("public", "private") != "public"

	client, err := env.GitHub()
	if err != nil {
		return err
	}
	me, err := client.Login(ctx)
	if err != nil {
		return err
	}
	// POST /user/repos creates under the caller's account only.
	if owner, repo, found := strings.Cut(strings.TrimRight(name, "/"), "/"); found {
		if !strings.EqualFold(owner, me) {
			return fmt.Errorf("rpo create: only repositories of your own account (%s) can be created", me)
		}
		name = repo
	}
	// GitHub rewrites other characters (a space becomes -), which would make
	// the directory checked below differ from the one cloned into.
	if !github.ValidName(name) {
		return fmt.Errorf("rpo create: %q is not a repository name GitHub keeps as given (letters, digits, '.', '-', '_')", layout.Redact(name))
	}
	loc, err := layout.Parse(me + "/" + name)
	if err != nil {
		return fmt.Errorf("rpo create: %w", err)
	}
	dir, cloned := layout.NewFinder(env.root()).Find(loc)
	if !cloned {
		dir = loc.Dir(env.root())
	}
	if exists(dir) {
		return fmt.Errorf("rpo create: %s already exists", dir)
	}

	r, err := client.CreateRepo(ctx, name, private)
	if err != nil {
		return err
	}
	// The repository stays on failure from here on. Deleting it would be a
	// second irreversible act on top of the first, and what went wrong may
	// be local.
	loc, err = layout.Parse(r.CloneURL)
	if err != nil {
		return fmt.Errorf("rpo create: %s was created, but its clone URL is unreadable: %w", r.FullName, err)
	}
	// Checked again on the name GitHub returned: clone would otherwise hand
	// back a clone that was already there as if it were the new one.
	if exists(loc.Dir(env.root())) {
		return fmt.Errorf("rpo create: %s was created, but %s already exists; not cloned", r.FullName, loc.Dir(env.root()))
	}
	dir, err = clone(env, loc, false)
	if err != nil {
		fmt.Fprintf(env.Stderr, "rpo create: %s exists on GitHub but could not be cloned\n", r.FullName)
		return err
	}
	if err := client.Apply(ctx, r.FullName, r.Private); err != nil {
		// The clone is there either way, and a caller doing cd "$(rpo create)"
		// needs its path.
		fmt.Fprintln(env.Stdout, dir)
		return fmt.Errorf("rpo create: %s was cloned to %s but its settings did not all apply: %w", r.FullName, dir, err)
	}
	if r.Private && len(github.Skipped) > 0 {
		fmt.Fprintf(env.Stderr, "rpo create: skipped on a private repository: %s (GitHub Free does not enforce them there)\n",
			strings.Join(github.Skipped, ", "))
	}
	fmt.Fprintln(env.Stdout, dir)
	return nil
}

// originRepo is the GitHub repository origin names. Read from origin rather than
// left to gh's notion of the current repository: in a clone of a fork that is
// the base repository, and a ruleset with no bypass actor would land upstream.
func originRepo() (string, error) {
	out, err := exec.Command("git", "remote", "get-url", "origin").Output()
	if err != nil {
		return "", errors.New("rpo setup: no origin remote here; name the repository")
	}
	origin := strings.TrimSpace(string(out))
	loc, err := layout.Parse(origin)
	if err != nil || loc.Host != github.Host || !github.ValidNWO(loc.Path) {
		return "", fmt.Errorf("rpo setup: origin is not a GitHub repository: %s", layout.Redact(origin))
	}
	return loc.Path, nil
}

func cmdSetup(ctx context.Context, env Env, p parsed) error {
	nwo, given, err := p.operand("repository")
	if err != nil {
		return err
	}
	if p.has("print-ruleset") {
		return github.WriteRuleset(env.Stdout)
	}
	// Checked before GitHub is reached for, so a typo is reported as one.
	if given {
		if !github.ValidNWO(nwo) {
			return fmt.Errorf("rpo setup: expected <owner>/<repo>, got '%s'", layout.Redact(nwo))
		}
	} else if nwo, err = originRepo(); err != nil {
		return err
	}

	client, err := env.GitHub()
	if err != nil {
		return err
	}
	if p.has("dry-run") {
		return client.Report(ctx, env.Stdout, nwo)
	}
	r, err := client.Repo(ctx, nwo)
	if err != nil {
		return err
	}
	// The ruleset carries no bypass actor, so applying it takes away the
	// caller's own push to the default branch. --dry-run is how that is seen
	// coming.
	applyErr := client.Apply(ctx, r.FullName, r.Private)
	if err := client.Report(ctx, env.Stdout, r.FullName); err != nil {
		return errors.Join(applyErr, err)
	}
	return applyErr
}

// sources is GitHub always, and Azure DevOps when az is installed. only
// restricts it to one, and then a missing az is an error rather than a skip.
func sources(env Env, only string) ([]remote.Source, error) {
	switch only {
	case "":
		s := []remote.Source{remote.GitHubSource(env.GitHub)}
		if env.AzureAvailable() {
			s = append(s, remote.AzureSource())
		}
		return s, nil
	case remote.GitHub:
		return []remote.Source{remote.GitHubSource(env.GitHub)}, nil
	case remote.Azure:
		if !env.AzureAvailable() {
			return nil, errors.New("rpo remote: az is not installed")
		}
		return []remote.Source{remote.AzureSource()}, nil
	default:
		return nil, fmt.Errorf("rpo remote: unknown source %q (github or azure)", only)
	}
}

func cmdRemote(ctx context.Context, env Env, p parsed) error {
	if len(p.operands) > 0 {
		return p.misuse(p.errorf("takes no operand"))
	}
	only := p.value("source")
	// "" means every source to sources(), which --source= must not mean.
	if p.has("source") && only == "" {
		return errors.New(`rpo remote: unknown source "" (github or azure)`)
	}
	srcs, err := sources(env, only)
	if err != nil {
		return err
	}
	cachePath := remote.CachePath(env.Getenv, env.Home)
	var repos []remote.Repo
	var results []remote.Result
	// Always fetched: a script calling this must not get a stale answer. The
	// cache only serves the picker.
	for r := range remote.FetchAll(ctx, srcs) {
		repos = append(repos, r.Repos...)
		results = append(results, r)
	}
	fetchErr := recordResults(env, "rpo remote", remote.LoadCache(cachePath), cachePath, results)
	repos = remote.Visible(repos, p.has("all"))
	if p.has("missing") {
		repos = remote.Missing(repos, env.root())
	}
	remote.Sort(repos)
	for _, r := range repos {
		fmt.Fprintln(env.Stdout, r.Rel())
	}
	return fetchErr
}

// recordResults updates the cache from the listings, warning rather than
// failing when it cannot be written, and returns the listings' errors.
func recordResults(env Env, cmd string, cache remote.Cache, path string, results []remote.Result) error {
	var errs []error
	for _, r := range results {
		cache.Record(r, now())
		errs = append(errs, r.Err)
	}
	if err := cache.Save(path); err != nil {
		fmt.Fprintf(env.Stderr, "%s: could not write the cache: %v\n", cmd, err)
	}
	return errors.Join(errs...)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
