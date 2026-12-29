package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/halkn/rpo/internal/github"
	"github.com/halkn/rpo/internal/github/githubtest"
	"github.com/halkn/rpo/internal/remote"
	"github.com/halkn/rpo/internal/testutil"
)

// gitStub stands in for git: a clone creates <dest>/.git, and pull writes to
// stdout the way the real one does, where only the path may appear.
const gitStub = `case "$1" in
  clone) mkdir -p "$4/.git" ;;
  -C) echo "Already up to date." ;;
  remote) echo "$ORIGIN" ;;
esac`

type run struct {
	t      *testing.T
	root   string
	cache  string
	log    string
	gh     *githubtest.Server
	stdout string
	stderr string
	code   int
	env    Env
}

func newRun(t *testing.T) *run {
	t.Helper()
	r := &run{t: t, root: t.TempDir(), cache: t.TempDir(), gh: githubtest.New(t)}
	r.log = testutil.Stub(t, map[string]string{"git": gitStub})
	r.env = Env{
		Getenv: func(k string) string {
			switch k {
			case "REPO_ROOT":
				return r.root
			case "XDG_CACHE_HOME":
				return r.cache
			}
			return ""
		},
		Home:             "/nonexistent",
		GitHub:           func() (*github.Client, error) { return github.New(r.gh.Transport()) },
		AzureAvailable:   func() bool { return false },
		StdoutIsTerminal: func() bool { return false },
	}
	return r
}

func (r *run) run(args ...string) *run {
	r.t.Helper()
	var stdout, stderr bytes.Buffer
	r.env.Stdin, r.env.Stdout, r.env.Stderr = strings.NewReader(""), &stdout, &stderr
	r.env.Terminal = func() (*os.File, error) {
		if len(args) > 1 {
			r.t.Errorf("%q asked for a terminal; a command given arguments must fail instead of opening the picker", args)
		}
		return nil, nil
	}
	r.code = Run(context.Background(), args, r.env)
	r.stdout, r.stderr = stdout.String(), stderr.String()
	return r
}

// fail runs a command that returns err, for errors that otherwise take the
// picker to produce.
func (r *run) fail(err error) {
	r.t.Helper()
	saved := commands
	defer func() { commands = saved }()
	commands = append(slices.Clone(saved), command{
		name: "fail",
		run:  func(context.Context, Env, parsed) error { return err },
	})
	r.run("fail")
}

func (r *run) calls() []string {
	var out []string
	for _, c := range testutil.Calls(r.t, r.log) {
		out = append(out, strings.ReplaceAll(c, r.root, "<root>"))
	}
	return out
}

func (r *run) mkdir(rel string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Join(r.root, rel), 0o755); err != nil {
		r.t.Fatal(err)
	}
}

func TestRoot(t *testing.T) {
	r := newRun(t).run("root")
	if r.code != 0 || r.stdout != r.root+"\n" {
		t.Errorf("root: %d %q", r.code, r.stdout)
	}
}

func TestVersion(t *testing.T) {
	r := newRun(t)
	r.env.Version = "v1.2.3"
	r.run("--version")
	if r.code != 0 || r.stdout != "v1.2.3\n" || r.stderr != "" {
		t.Errorf("--version: %d %q %q", r.code, r.stdout, r.stderr)
	}
}

func TestList(t *testing.T) {
	r := newRun(t)
	r.mkdir("github.com/halkn/dotfiles/.git")
	r.mkdir("dev.azure.com/org/project/repo/.git")
	r.run("list")
	if r.stdout != "dev.azure.com/org/project/repo\ngithub.com/halkn/dotfiles\n" {
		t.Errorf("list = %q", r.stdout)
	}
	r.run("list", "--full-path", "dot")
	if r.stdout != r.root+"/github.com/halkn/dotfiles\n" {
		t.Errorf("list --full-path = %q", r.stdout)
	}
	r.mkdir("github.com/dotorg/a/.git")
	r.run("list", "dot")
	if r.stdout != "github.com/halkn/dotfiles\ngithub.com/dotorg/a\n" {
		t.Errorf("list ranked = %q", r.stdout)
	}
	if r.run("list", "zzz"); r.code != 0 || r.stdout != "" {
		t.Errorf("list with no match: %d %q", r.code, r.stdout)
	}
}

func TestGetClonesWhereTheSpecSays(t *testing.T) {
	cases := map[string]string{
		"halkn/dotfiles":                              "git clone -- https://github.com/halkn/dotfiles <root>/github.com/halkn/dotfiles",
		"git@github.com:halkn/dotfiles.git":           "git clone -- git@github.com:halkn/dotfiles.git <root>/github.com/halkn/dotfiles",
		"https://dev.azure.com/org/project/_git/repo": "git clone -- https://dev.azure.com/org/project/_git/repo <root>/dev.azure.com/org/project/repo",
	}
	for spec, want := range cases {
		r := newRun(t).run("get", spec)
		if r.code != 0 {
			t.Errorf("get %s: %d %s", spec, r.code, r.stderr)
		}
		if got := r.calls(); !slices.Equal(got, []string{want}) {
			t.Errorf("get %s: calls = %q", spec, got)
		}
		if !strings.HasPrefix(r.stdout, r.root+"/") || strings.Count(r.stdout, "\n") != 1 {
			t.Errorf("get %s: stdout = %q", spec, r.stdout)
		}
	}
}

func TestGetBareNameAsksGitHubForTheLogin(t *testing.T) {
	r := newRun(t)
	r.gh.On("GET user", 200, `{"login":"halkn"}`)
	r.run("get", "a-name")
	want := []string{"git clone -- https://github.com/halkn/a-name <root>/github.com/halkn/a-name"}
	if got := r.calls(); r.code != 0 || !slices.Equal(got, want) {
		t.Errorf("calls = %q (%d %s)", got, r.code, r.stderr)
	}
}

func TestGetExistingClone(t *testing.T) {
	r := newRun(t)
	r.mkdir("github.com/halkn/present/.git")
	r.run("get", "halkn/present")
	if r.stdout != r.root+"/github.com/halkn/present\n" || len(r.calls()) != 0 {
		t.Errorf("get (cloned): %q %q", r.stdout, r.calls())
	}
	// pull prints to stdout; only the path may reach the caller's $(...).
	r.run("get", "-u", "halkn/present")
	if r.stdout != r.root+"/github.com/halkn/present\n" {
		t.Errorf("get -u stdout = %q", r.stdout)
	}
	if got := r.calls(); len(got) != 1 || !strings.Contains(got[0], "pull --ff-only") {
		t.Errorf("get -u calls = %q", got)
	}
}

// A directory with no .git is an interrupted clone, not one to hand back.
func TestGetDirectoryWithoutGit(t *testing.T) {
	r := newRun(t)
	r.mkdir("github.com/halkn/bogus")
	r.run("get", "halkn/bogus")
	if got := r.calls(); len(got) != 1 || !strings.HasPrefix(got[0], "git clone") {
		t.Errorf("calls = %q", got)
	}
}

func TestGetRefusesAPathOutsideTheLayout(t *testing.T) {
	r := newRun(t).run("get", "https://github.com/halkn/../../etc")
	if r.code == 0 || len(r.calls()) != 0 {
		t.Errorf("code %d, calls %q", r.code, r.calls())
	}
}

// With no spec and no terminal, there is nothing to pick on.
func TestGetWithoutSpecOffATerminal(t *testing.T) {
	r := newRun(t).run("get")
	if r.code != 1 || !strings.Contains(r.stderr, "usage: rpo get") {
		t.Errorf("get: %d %q", r.code, r.stderr)
	}
}

func TestGitExitStatusPassesThrough(t *testing.T) {
	r := newRun(t)
	testutil.Stub(t, map[string]string{"git": "exit 128"})
	r.run("get", "halkn/x")
	if r.code != 128 || r.stdout != "" {
		t.Errorf("code %d stdout %q", r.code, r.stdout)
	}
}

// Each of several failures names its repository, and the status is still git's.
func TestRunReportsEveryFailure(t *testing.T) {
	failure := func(key string) error {
		return fmt.Errorf("rpo get: %s: %w", key, &exitError{code: 128, err: errors.New("git clone failed")})
	}
	r := newRun(t)
	r.fail(errors.Join(failure("a/1"), failure("a/2")))
	if r.code != 128 || r.stderr != "rpo get: a/1: git clone failed\nrpo get: a/2: git clone failed\n" {
		t.Errorf("failed clones: %d %q", r.code, r.stderr)
	}
	r.fail(&exitError{code: exitCanceled})
	if r.code != exitCanceled || r.stderr != "" {
		t.Errorf("canceled picker: %d %q", r.code, r.stderr)
	}
}

// writerFunc lets a test act at the moment something is printed.
type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }

// Ctrl-C reaches git and rpo alike. Whichever notices first, the repositories
// not yet started are left alone.
func TestInterruptStopsTheRemainingClones(t *testing.T) {
	repos := []remote.Repo{
		{Host: "github.com", Path: "a/1"},
		{Host: "github.com", Path: "a/2"},
		{Host: "github.com", Path: "a/3"},
	}
	cloneRepos := func(r *run, cancelOnPath bool) {
		saved := commands
		defer func() { commands = saved }()
		commands = append(slices.Clone(saved), command{
			name: "clone-all",
			run: func(ctx context.Context, env Env, _ parsed) error {
				ctx, cancel := context.WithCancel(ctx)
				defer cancel()
				out := env.Stdout
				env.Stdout = writerFunc(func(b []byte) (int, error) {
					if cancelOnPath {
						cancel()
					}
					return out.Write(b)
				})
				return cloneAll(ctx, env, repos)
			},
		})
		r.run("clone-all")
	}

	r := newRun(t)
	cloneRepos(r, true)
	if r.code != exitCanceled || r.stdout != r.root+"/github.com/a/1\n" || len(r.calls()) != 1 {
		t.Errorf("between clones: %d %q %q %q", r.code, r.stdout, r.stderr, r.calls())
	}

	r = newRun(t)
	r.log = testutil.Stub(t, map[string]string{"git": `case "$4" in
  */a/1*) exit 128 ;;
  */a/2*) kill -INT $$ ;;
esac`})
	cloneRepos(r, false)
	if r.code != exitCanceled || r.stdout != "" || len(r.calls()) != 2 || !strings.Contains(r.stderr, "a/1: git clone failed") {
		t.Errorf("during a clone: %d %q %q %q", r.code, r.stdout, r.stderr, r.calls())
	}
}

func TestCreate(t *testing.T) {
	for _, c := range []struct {
		args    []string
		private string
	}{
		{nil, "true"},
		{[]string{"--public"}, "false"},
		{[]string{"--private", "--public", "--private"}, "true"},
		{[]string{"--public", "--private", "--public"}, "false"},
	} {
		r := newRun(t)
		r.gh.On("GET user", 200, `{"login":"halkn"}`)
		priv := c.private == "true"
		r.gh.On("POST user/repos", 201, `{"full_name":"halkn/x","clone_url":"https://github.com/halkn/x.git","private":`+c.private+`}`)
		r.gh.On("GET repos/halkn/x/rulesets?includes_parents=false&per_page=100", 200, `[]`)
		r.gh.On("POST repos/halkn/x/rulesets", 201, `{}`)
		r.gh.On("PATCH repos/halkn/x", 200, `{}`)
		r.gh.On("PUT repos/halkn/x/vulnerability-alerts", 204, ``)
		r.gh.On("PUT repos/halkn/x/automated-security-fixes", 204, ``)
		r.run(append([]string{"create", "x"}, c.args...)...)
		if r.code != 0 || r.stdout != r.root+"/github.com/halkn/x\n" {
			t.Errorf("create %q: %d %q %s", c.args, r.code, r.stdout, r.stderr)
		}
		post := ""
		for _, call := range r.gh.Calls() {
			if strings.HasPrefix(call, "POST user/repos") {
				post = call
			}
		}
		if !strings.Contains(post, `"private":`+c.private) {
			t.Errorf("create %q: %s", c.args, post)
		}
		if priv != strings.Contains(r.stderr, "skipped on a private repository") {
			t.Errorf("create %q: stderr %q", c.args, r.stderr)
		}
	}
}

// The clone exists whatever happened to the settings, so its path is still
// what `cd "$(rpo create x)"` gets.
func TestCreatePrintsThePathWhenSettingsFail(t *testing.T) {
	r := newRun(t)
	r.gh.On("GET user", 200, `{"login":"halkn"}`)
	r.gh.On("POST user/repos", 201, `{"full_name":"halkn/x","clone_url":"https://github.com/halkn/x.git","private":false}`)
	r.gh.On("GET repos/halkn/x/rulesets?includes_parents=false&per_page=100", 500, `{}`)
	r.gh.On("PATCH repos/halkn/x", 200, `{}`)
	r.gh.On("PUT repos/halkn/x/vulnerability-alerts", 204, ``)
	r.gh.On("PUT repos/halkn/x/automated-security-fixes", 204, ``)
	r.run("create", "x", "--public")
	if r.code == 0 || r.stdout != r.root+"/github.com/halkn/x\n" || !strings.Contains(r.stderr, "did not all apply") {
		t.Errorf("create: %d %q %q", r.code, r.stdout, r.stderr)
	}
}

// What went wrong may be local, so the repository is left for the user to
// clone or delete. Any request but the two registered fails the test.
func TestCreateKeepsTheRepositoryWhenTheCloneFails(t *testing.T) {
	r := newRun(t)
	testutil.Stub(t, map[string]string{"git": "exit 128"})
	r.gh.On("GET user", 200, `{"login":"halkn"}`)
	r.gh.On("POST user/repos", 201, `{"full_name":"halkn/x","clone_url":"https://github.com/halkn/x.git","private":true}`)
	r.run("create", "x")
	if r.code != 128 || r.stdout != "" || !strings.Contains(r.stderr, "halkn/x exists on GitHub but could not be cloned") {
		t.Errorf("create: %d %q %q", r.code, r.stdout, r.stderr)
	}
}

func TestCreateRefusesAnotherOwnerAndAnExistingDirectory(t *testing.T) {
	r := newRun(t)
	r.gh.On("GET user", 200, `{"login":"halkn"}`)
	r.run("create", "someone/x")
	if r.code == 0 || !strings.Contains(r.stderr, "your own account") {
		t.Errorf("other owner: %d %q", r.code, r.stderr)
	}
	r.mkdir("github.com/halkn/here")
	r.run("create", "here")
	if r.code == 0 || !strings.Contains(r.stderr, "already exists") {
		t.Errorf("existing: %d %q", r.code, r.stderr)
	}
}

func TestSetupPrivateSkipsAndSaysSo(t *testing.T) {
	r := newRun(t)
	repo := `{"full_name":"halkn/x","private":true,"default_branch":"main"}`
	r.gh.On("GET repos/halkn/x", 200, repo)
	r.gh.On("PATCH repos/halkn/x", 200, `{}`)
	r.gh.On("PUT repos/halkn/x/vulnerability-alerts", 204, ``)
	r.gh.On("PUT repos/halkn/x/automated-security-fixes", 204, ``)
	r.run("setup", "halkn/x")
	if r.code != 0 || !strings.Contains(r.stdout, "skipped (private)") {
		t.Errorf("setup: %d %q %s", r.code, r.stdout, r.stderr)
	}
}

func TestSetupReadsOrigin(t *testing.T) {
	r := newRun(t)
	t.Setenv("ORIGIN", "git@github.com:halkn/x.git")
	r.gh.On("GET repos/halkn/x", 200, `{"full_name":"halkn/x","private":true}`)
	r.run("setup", "--dry-run")
	if r.code != 0 || !strings.Contains(r.stdout, "halkn/x (private)") {
		t.Errorf("setup: %d %q %s", r.code, r.stdout, r.stderr)
	}
	// In a clone of a fork, gh's current repository and the upstream remote
	// are someone else's.
	if got := r.calls(); !slices.Equal(got, []string{"git remote get-url origin"}) {
		t.Errorf("setup must take its target from origin alone: calls = %q", got)
	}
	t.Setenv("ORIGIN", "https://dev.azure.com/o/p/_git/r")
	r.run("setup", "--dry-run")
	if r.code == 0 || !strings.Contains(r.stderr, "not a GitHub repository") {
		t.Errorf("setup (azure origin): %d %q", r.code, r.stderr)
	}
}

// What fails to parse goes to stderr, and from there into terminal and CI logs.
func TestErrorsHideCredentials(t *testing.T) {
	for _, spec := range []string{
		"https://user:DUMMYTOKEN@dev.azure.com/org/proj/_git/repo/extra/..",
		"https://DUMMYTOKEN@example.com/x",
		"https://example.com/x?token=DUMMYTOKEN",
		"https://user:DUMMYTOKEN@example.com/%zz",
		"https://user:DUMMYTOKEN/rest@example.com/x",
		"https://user:1/DUMMYTOKEN@example.com/..",
		"https://DUMMYTOKEN?rest@example.com/a/b",
		"https://DUMMYTOKEN#rest@example.com/a/b",
		"ftp://user:DUMMYTOKEN@example.com/a/b",
		"user:DUMMYTOKEN@example.com/..",
		`user:DUMMYTOKEN\x@example.com/a`,
		"DUMMYTOKEN@example.com/a/b/..",
		// A URL missing its scheme, which would otherwise be cloned into a
		// directory named after the token.
		"user:DUMMYTOKEN@example.com/a/b",
		"user:1/DUMMYTOKEN@example.com/a/b",
		"me@example.com:1/DUMMYTOKEN@example.com/a/b",
		"user:1/DUMMYTOKEN@gitserver/a/b",
		"user:1/DUMMYTOKEN@gitserver",
		// A / in the password ends the host early, and the rest is the path.
		"https://user:1/DUMMYTOKEN@example.com/a/b",
		"https://me@example.com:1/DUMMYTOKEN@example.com/a/b",
		"https://user:/DUMMYTOKEN@example.com/a/b",
		"https://user:1/a/b?DUMMYTOKEN@example.com/a/b",
		"https://user:1/a/b#DUMMYTOKEN@gitserver",
		"me@example.com:DUMMYTOKEN@example.com/a/b",
		"DUMMYTOKEN@example.com/a/b",
		"DUMMYTOKEN@example.com/a",
	} {
		r := newRun(t)
		t.Setenv("ORIGIN", spec)
		for _, args := range [][]string{{"setup"}, {"setup", spec}, {"get", spec}, {"cd", spec}, {spec}} {
			r.run(args...)
			if r.code == 0 || r.stderr == "" || strings.Contains(r.stdout+r.stderr, "DUMMYTOKEN") {
				t.Errorf("%q with origin %q: %d %q", args, spec, r.code, r.stderr)
			}
		}
	}
	r := newRun(t)
	r.gh.On("GET user", 200, `{"login":"halkn"}`)
	r.run("create", "user:DUMMYTOKEN@example.com")
	if r.code == 0 || r.stderr == "" || strings.Contains(r.stdout+r.stderr, "DUMMYTOKEN") {
		t.Errorf("create: %d %q", r.code, r.stderr)
	}
	// What is not secret still says which repository was meant.
	r = newRun(t)
	t.Setenv("ORIGIN", "https://user:DUMMYTOKEN@dev.azure.com/org/proj/_git/repo")
	r.run("setup")
	if strings.Contains(r.stderr, "DUMMYTOKEN") || !strings.Contains(r.stderr, "https://dev.azure.com/org/proj/_git/repo") {
		t.Errorf("setup: %q", r.stderr)
	}
}

func TestSetupPrintRulesetNeedsNoLogin(t *testing.T) {
	r := newRun(t)
	r.env.GitHub = nil
	r.run("setup", "--print-ruleset")
	if r.code != 0 || !strings.Contains(r.stdout, `"~DEFAULT_BRANCH"`) {
		t.Errorf("print-ruleset: %d %q", r.code, r.stdout)
	}
}

func TestRemote(t *testing.T) {
	r := newRun(t)
	r.mkdir("github.com/halkn/have/.git")
	r.gh.On("GET user/repos?affiliation=owner&per_page=100&page=1", 200, `[
		{"clone_url":"https://github.com/halkn/have.git"},
		{"clone_url":"https://github.com/halkn/new.git"},
		{"clone_url":"https://github.com/halkn/old.git","archived":true},
		{"clone_url":"https://github.com/halkn/fork.git","fork":true}]`)
	r.run("remote")
	if r.stdout != "github.com/halkn/have\ngithub.com/halkn/new\n" {
		t.Errorf("remote = %q %s", r.stdout, r.stderr)
	}
	r.run("remote", "--missing")
	if r.stdout != "github.com/halkn/new\n" {
		t.Errorf("remote --missing = %q", r.stdout)
	}
	r.run("remote", "--all")
	if strings.Count(r.stdout, "\n") != 4 {
		t.Errorf("remote --all = %q", r.stdout)
	}
	if _, err := os.Stat(filepath.Join(r.cache, "rpo", "remote.json")); err != nil {
		t.Errorf("cache not written: %v", err)
	}
	r.run("remote", "--source", "azure")
	if r.code == 0 || !strings.Contains(r.stderr, "az is not installed") {
		t.Errorf("remote --source azure: %d %q", r.code, r.stderr)
	}
}

func TestArguments(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"nope"}, "rpo: unknown subcommand"},
		{[]string{"setup", "--nope"}, "rpo setup: unknown option"},
		{[]string{"setup", "halkn/one", "halkn/two"}, "rpo setup: expected at most one repository"},
		{[]string{"get", "--nope", "halkn/dotfiles"}, "rpo get: unknown option"},
		{[]string{"get", ""}, "usage: rpo get"},
		{[]string{"get", "", "halkn/x"}, "rpo get: expected at most one repository"},
		{[]string{"setup", "", "halkn/x"}, "rpo setup: expected at most one repository"},
		{[]string{"create"}, "usage: rpo create"},
		{[]string{"list", "a", "b"}, "rpo list: expected at most one query"},
		{[]string{"list", "--"}, "rpo list: unknown option: --"},
		{[]string{"setup", "nwo-without-a-slash"}, "rpo setup: expected <owner>/<repo>"},
		{[]string{"remote", "--source"}, "needs a value"},
		{[]string{"remote", "--source="}, "unknown source"},
		{[]string{"remote", "--source", ""}, "unknown source"},
		{[]string{"get", "-u"}, "rpo get: -u needs a repository"},
	}
	for _, c := range cases {
		r := newRun(t).run(c.args...)
		if r.code == 0 || !strings.Contains(r.stderr, c.want) {
			t.Errorf("%q: %d %q", c.args, r.code, r.stderr)
		}
		if len(r.calls()) != 0 || len(r.gh.Calls()) != 0 {
			t.Errorf("%q reached git or GitHub", c.args)
		}
	}
	// -h wins over whatever else is on the line, bundled or not.
	for _, args := range [][]string{{"create", "--nope", "-h"}, {"list", "a", "b", "-h"}, {"get", "-uh"}} {
		r := newRun(t).run(args...)
		if r.code != 0 || !strings.HasPrefix(r.stdout, "usage: rpo ") {
			t.Errorf("%q: %d %q", args, r.code, r.stdout)
		}
	}
}

// What `remote` prints for an Azure repository whose names need escaping has
// to clone from a valid URL and land where the listing said.
func TestRemoteOutputRoundTripsThroughGet(t *testing.T) {
	r := newRun(t).run("get", "dev.azure.com/org/My Proj/レポ")
	want := []string{"git clone -- https://dev.azure.com/org/My%20Proj/_git/%E3%83%AC%E3%83%9D <root>/dev.azure.com/org/My Proj/レポ"}
	if got := r.calls(); r.code != 0 || !slices.Equal(got, want) {
		t.Errorf("calls = %q (%d %s)", got, r.code, r.stderr)
	}
}

// A clone whose directory differs only in case is the same repository.
func TestGetFindsACloneDifferingInCase(t *testing.T) {
	r := newRun(t)
	r.mkdir("github.com/halkn/rpo/.git")
	r.run("get", "Halkn/Rpo")
	if r.stdout != r.root+"/github.com/halkn/rpo\n" || len(r.calls()) != 0 {
		t.Errorf("get: %q %q", r.stdout, r.calls())
	}
}

// The same holds when that clone is a symlink, but not when the link is dead.
func TestSymlinkedCloneDifferingInCase(t *testing.T) {
	r := newRun(t)
	r.mkdir("github.com/halkn")
	clone := t.TempDir()
	if err := os.Mkdir(filepath.Join(clone, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, target := range map[string]string{"Rpo": clone, "Dead": filepath.Join(clone, "nowhere")} {
		if err := os.Symlink(target, filepath.Join(r.root, "github.com/halkn", name)); err != nil {
			t.Fatal(err)
		}
	}
	r.run("get", "halkn/rpo")
	if r.stdout != r.root+"/github.com/halkn/Rpo\n" || len(r.calls()) != 0 {
		t.Errorf("get: %q %q", r.stdout, r.calls())
	}
	r.gh.On("GET user/repos?affiliation=owner&per_page=100&page=1", 200, `[
		{"clone_url":"https://github.com/halkn/rpo.git"},
		{"clone_url":"https://github.com/halkn/dead.git"}]`)
	r.run("remote", "--missing")
	if r.stdout != "github.com/halkn/dead\n" {
		t.Errorf("remote --missing = %q %s", r.stdout, r.stderr)
	}
}

func TestGetRefusesRemoteHelpers(t *testing.T) {
	for _, spec := range []string{"ext::sh -c touch% /tmp/pwned", "file:///etc/x/y", "fd::17/x"} {
		r := newRun(t).run("get", spec)
		if r.code == 0 || len(r.calls()) != 0 {
			t.Errorf("get %q: code %d, calls %q", spec, r.code, r.calls())
		}
	}
}

func TestSetupRefusesUnsafeNames(t *testing.T) {
	for _, nwo := range []string{"../user", "./user", "halkn/..", "halkn/.", "ha?lkn/x", "halkn/x y", "halkn/x?y"} {
		r := newRun(t).run("setup", nwo)
		if r.code == 0 || len(r.gh.Calls()) != 0 {
			t.Errorf("setup %q: code %d, calls %q", nwo, r.code, r.gh.Calls())
		}
	}
}

func TestSetupRefusesUnsafeNamesFromOrigin(t *testing.T) {
	for _, origin := range []string{"https://github.com/halkn/x%3Fy", "git@github.com:ha lkn/x", "https://github.com/halkn/x/y"} {
		r := newRun(t)
		t.Setenv("ORIGIN", origin)
		r.run("setup")
		if r.code == 0 || len(r.gh.Calls()) != 0 {
			t.Errorf("setup with origin %q: code %d, calls %q", origin, r.code, r.gh.Calls())
		}
	}
}

func TestCreateRefusesANameGitHubWouldRewrite(t *testing.T) {
	r := newRun(t)
	r.gh.On("GET user", 200, `{"login":"halkn"}`)
	r.run("create", "my repo")
	if r.code == 0 || slices.ContainsFunc(r.gh.Calls(), func(c string) bool { return strings.HasPrefix(c, "POST") }) {
		t.Errorf("create: %d %q", r.code, r.gh.Calls())
	}
}

func TestCreateDoesNotReuseAnExistingDirectoryUnderTheReturnedName(t *testing.T) {
	r := newRun(t)
	r.gh.On("GET user", 200, `{"login":"halkn"}`)
	r.gh.On("POST user/repos", 201, `{"full_name":"halkn/other","clone_url":"https://github.com/halkn/other.git","private":true}`)
	r.mkdir("github.com/halkn/other/.git")
	r.run("create", "x")
	if r.code == 0 || r.stdout != "" || !strings.Contains(r.stderr, "not cloned") {
		t.Errorf("create: %d %q %q", r.code, r.stdout, r.stderr)
	}
}
