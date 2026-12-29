package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/halkn/rpo/internal/testutil"
)

// TestMain lets the test binary stand in for rpo, so the shell scripts are run
// against the real command.
func TestMain(m *testing.M) {
	if os.Getenv("RPO_TEST_AS_COMMAND") != "" {
		os.Exit(Run(context.Background(), os.Args[1:], Env{
			Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr,
			Getenv:           os.Getenv,
			AzureAvailable:   func() bool { return false },
			Terminal:         func() (*os.File, error) { return nil, nil },
			StdoutIsTerminal: func() bool { return false },
		}))
	}
	os.Exit(m.Run())
}

// bash runs script with both scripts loaded, from the root.
func bash(t *testing.T, script string) string {
	t.Helper()
	return runShell(t, `eval "$(command rpo init bash)"; eval "$(command rpo completion bash)"; cd "$REPO_ROOT"; `+script,
		"bash", "--noprofile", "--norc", "-c")
}

// runShell runs script in shell with rpo on PATH and clones under $REPO_ROOT.
func runShell(t *testing.T, script, shell string, args ...string) string {
	t.Helper()
	if _, err := exec.LookPath(shell); err != nil {
		t.Skip(shell + " is not installed")
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// Resolved, because $PWD is compared and macOS's temporary directory is
	// behind a symlink.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{
		"github.com/halkn/rpo", "github.com/halkn/Rust", "github.com/halkn/dotfiles",
		"dev.azure.com/org/My Project/repo", "dev.azure.com/org/odd/a`id`", "dev.azure.com/org/odd/it's",
		`dev.azure.com/org/dq/a"b`, "dev.azure.com/org/dq/a$b", "dev.azure.com/org/dq/a`b",
		`dev.azure.com/org/dq/a\b`, "dev.azure.com/org/dq/a!b", "dev.azure.com/org/dq/ok",
	} {
		if err := os.MkdirAll(filepath.Join(root, rel, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	testutil.Stub(t, map[string]string{"rpo": `RPO_TEST_AS_COMMAND=1 exec "$SELF" "$@"`})
	cmd := exec.Command(shell, append(args, script)...)
	// Under -race every process otherwise sleeps a second as it exits.
	cmd.Env = append(os.Environ(), "SELF="+self, "REPO_ROOT="+root, "GORACE=atexit_sleep_ms=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", shell, err, out)
	}
	return strings.ReplaceAll(string(out), root, "<root>")
}

func TestInitBash(t *testing.T) {
	cases := []struct{ script, want string }{
		{`rpo cd dotfiles; pwd`, "<root>/github.com/halkn/dotfiles\n"},
		{`rpo cd "My Project"; pwd`, "<root>/dev.azure.com/org/My Project/repo\n"},
		{`rpo cd nope 2>/dev/null; echo $?; pwd`, "1\n<root>\n"},
		{`rpo cd --help; echo $?; pwd`, "usage: rpo cd [<query>]\n0\n<root>\n"},
		{`rpo root; pwd`, "<root>\n<root>\n"},
		{`rpo nope 2>/dev/null; echo $?`, "1\n"},
		// In $(...) the function changes the subshell's directory and prints nothing.
		{`echo "[$(rpo cd dotfiles)]"; pwd`, "[]\n<root>\n"},
		{`command rpo cd dotfiles; pwd`, "<root>/github.com/halkn/dotfiles\n<root>\n"},
	}
	for _, c := range cases {
		if got := bash(t, c.script); got != c.want {
			t.Errorf("%s: %q, want %q", c.script, got, c.want)
		}
	}
}

func TestCompletionBash(t *testing.T) {
	cases := []struct{ words, want string }{
		{`rpo cd dot`, "dotfiles\n"},
		{`rpo cd org/My\\\ P`, `org/My\ Project/repo` + "\n"},
		{`rpo cd \"org/My\ P`, "org/My Project/repo\n"},
		{`rpo cd \'org/My\ P`, "org/My Project/repo\n"},
		// Inserted as it is, a name must not end the quote or run as a command.
		{`rpo cd org/odd/`, "org/odd/a\\`id\\`\norg/odd/it\\'s\n"},
		{`rpo cd \"org/odd/`, "org/odd/it's\n"},
		{`rpo cd \'org/odd/`, "org/odd/a`id`\n"},
		// Each character that double quotes still expand, or that ends them.
		{`rpo cd \"org/dq/`, "org/dq/ok\n"},
		// Readline cuts the word back to what the candidates share, so one that
		// differs in case would take away what was typed.
		{`rpo cd halkn/r`, "halkn/rpo\n"},
		{`rpo cd halkn/ru`, "halkn/Rust\n"},
		{`rpo cd nope`, ""},
		{`rpo roo`, "root\n"},
	}
	for _, c := range cases {
		script := `COMP_WORDS=(` + c.words + `); COMP_CWORD=$((${#COMP_WORDS[@]} - 1)); _rpo
for c in "${COMPREPLY[@]}"; do printf '%s\n' "$c"; done`
		if got := bash(t, script); got != c.want {
			t.Errorf("%s: %q, want %q", c.words, got, c.want)
		}
	}
}

// zshStubs stands in for what only exists while zsh completes a line, which
// takes a terminal. compadd is what quotes a name for the line, so these show
// the names as they are given to it.
const zshStubs = `compdef() { print -r -- "compdef $*"; }
compadd() { (( $#names )) && print -rl -- "${names[@]}"; return 0; }
typeset -A compstate
`

func TestCompletionZsh(t *testing.T) {
	cases := []struct{ quote, words, want string }{
		{``, `rpo cd dot`, "dotfiles\n"},
		{``, `rpo cd DOT`, "dotfiles\n"},
		{``, `rpo roo`, "root\n"},
		{``, `rpo cd nope`, ""},
		{``, `rpo cd org/My\\\ P`, "org/My Project/repo\n"},
		{`\"`, `rpo cd \"org/My\ P`, "org/My Project/repo\n"},
		{`\'`, `rpo cd \'org/My\ P`, "org/My Project/repo\n"},
		// Each kind of quote has its own idea of what a backslash escapes.
		{``, `rpo cd org/dq/a\\\\`, `org/dq/a\b` + "\n"},
		{`\'`, `rpo cd \'org/dq/a\\`, `org/dq/a\b` + "\n"},
		{`\"`, `rpo cd \"org/dq/a\\\$`, "org/dq/a$b\n"},
		{`\"`, `rpo cd \"org/dq/a\\b`, `org/dq/a\b` + "\n"},
		{`\"`, `rpo cd \"org/odd/it\'s`, "org/odd/it's\n"},
		// The words before the cursor are as typed too.
		{``, `rpo \"remote\" --source ''`, "azure\ngithub\n"},
	}
	for _, c := range cases {
		script := zshStubs + `eval "$(rpo completion zsh)"
compstate[quote]=` + c.quote + ` words=(` + c.words + `) CURRENT=$#words
PREFIX=${words[-1]#[\"\']}; _rpo`
		if got := runShell(t, script, "zsh", "-f", "-c"); got != "compdef _rpo rpo\n"+c.want {
			t.Errorf("%s: %q, want %q", c.words, got, c.want)
		}
	}
}

// From a file in $fpath, the first Tab runs the whole file as _rpo, and it has
// to complete rather than only define.
func TestCompletionZshAutoloaded(t *testing.T) {
	got := runShell(t, zshStubs+`dir=$REPO_ROOT; rpo completion zsh >$dir/_rpo; read -r first <$dir/_rpo; print -r -- $first
fpath=($dir) words=(rpo roo) CURRENT=2 PREFIX=roo
autoload -Uz _rpo; _rpo; _rpo`, "zsh", "-f", "-c")
	if want := "#compdef rpo\nroot\nroot\n"; got != want {
		t.Errorf("autoloaded: %q, want %q", got, want)
	}
}
