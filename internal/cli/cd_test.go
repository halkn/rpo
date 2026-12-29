package cli

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestCdResolvesToOneClone(t *testing.T) {
	r := newRun(t)
	r.mkdir("github.com/halkn/rpo/.git")
	r.mkdir("github.com/halkn/rpo-extra/.git")
	r.mkdir("github.com/halkn/dotfiles/.git")
	r.mkdir("github.com/other/dotfiles/.git")
	r.mkdir("dev.azure.com/org/My Project/repo/.git")
	cases := map[string]string{
		"rpo":                  "github.com/halkn/rpo", // not rpo-extra, which only contains it
		"RPO":                  "github.com/halkn/rpo",
		"extra":                "github.com/halkn/rpo-extra",
		"halkn/dotfiles":       "github.com/halkn/dotfiles",
		"halkn/dotfiles/":      "github.com/halkn/dotfiles",
		"github.com/halkn/rpo": "github.com/halkn/rpo",
		"My Project":           "dev.azure.com/org/My Project/repo",
	}
	for query, want := range cases {
		r.run("cd", query)
		if r.code != 0 || r.stdout != r.root+"/"+want+"\n" || r.stderr != "" {
			t.Errorf("cd %q: %d %q %q", query, r.code, r.stdout, r.stderr)
		}
	}
	if len(r.calls()) != 0 {
		t.Errorf("cd ran git: %q", r.calls())
	}
}

func TestCdFindsWhatGetFinds(t *testing.T) {
	r := newRun(t)
	r.mkdir("github.com/halkn/.github/.git")
	elsewhere := t.TempDir()
	if err := os.Mkdir(elsewhere+"/.git", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, r.root+"/github.com/halkn/linked"); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".github", "linked"} {
		want := r.root + "/github.com/halkn/" + name + "\n"
		if r.run("get", "halkn/"+name); r.stdout != want {
			t.Errorf("get %s: %q %q", name, r.stdout, r.stderr)
		}
		if r.run("cd", name); r.stdout != want {
			t.Errorf("cd %s: %q %q", name, r.stdout, r.stderr)
		}
	}
}

// An owner's old name kept as a link gives each of its clones two paths, which
// are still one clone.
func TestCdTakesAliasesAsOneClone(t *testing.T) {
	r := newRun(t)
	r.mkdir("github.com/me/rpo/.git")
	r.mkdir("github.com/me/both/.git")
	r.mkdir("github.com/other/both/.git")
	elsewhere := t.TempDir()
	if err := os.MkdirAll(elsewhere+"/tool/.git", 0o755); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"a-old-me": "me", "x": elsewhere, "y": elsewhere} {
		if err := os.Symlink(target, r.root+"/github.com/"+link); err != nil {
			t.Fatal(err)
		}
	}
	for query, want := range map[string]string{
		"rpo":          "github.com/me/rpo", // the path with no link in it
		"me/rpo":       "github.com/me/rpo",
		"a-old-me/rpo": "github.com/a-old-me/rpo",
		"tool":         "github.com/x/tool",
	} {
		if r.run("cd", query); r.stdout != r.root+"/"+want+"\n" {
			t.Errorf("cd %s: %q %q", query, r.stdout, r.stderr)
		}
	}
	if r.run("cd", "both"); r.code != 1 || !strings.Contains(r.stderr, "matches 2 clones") {
		t.Errorf("cd both: %d %q", r.code, r.stderr)
	}
	if r.run("__complete", "cd", "r"); r.stdout != "rpo\n" {
		t.Errorf("complete cd r: %q", r.stdout)
	}
	if r.run("__complete", "cd", "b"); r.stdout != "" {
		t.Errorf("complete cd b: %q", r.stdout)
	}
}

func TestCdRefusesWhatIsNotOneClone(t *testing.T) {
	r := newRun(t)
	r.mkdir("github.com/a/same/.git")
	r.mkdir("github.com/b/same/.git")
	cases := map[string][]string{
		"same":  {"matches 2 clones", "github.com/a/same", "github.com/b/same"},
		"other": {"no clone matches"},
		"sme":   {"no clone matches"}, // list and the picker match it; cd does not guess
		"/":     {"no clone matches"},
		"":      {"usage: rpo cd"},
	}
	for query, want := range cases {
		r.run("cd", query)
		if r.code != 1 || r.stdout != "" {
			t.Errorf("cd %q: %d %q", query, r.code, r.stdout)
		}
		for _, w := range want {
			if !strings.Contains(r.stderr, w) {
				t.Errorf("cd %q: stderr = %q, want %q", query, r.stderr, w)
			}
		}
	}
	// With no terminal there is nothing to pick on.
	if r.run("cd"); r.code != 1 || r.stdout != "" || !strings.HasPrefix(r.stderr, "usage: rpo cd") {
		t.Errorf("cd: %d %q %q", r.code, r.stdout, r.stderr)
	}
}

func TestCdOnATerminalSaysThePathIsAllItDid(t *testing.T) {
	r := newRun(t)
	r.mkdir("github.com/halkn/rpo/.git")
	r.env.StdoutIsTerminal = func() bool { return true }
	r.run("cd", "rpo")
	if r.code != 0 || r.stdout != r.root+"/github.com/halkn/rpo\n" || !strings.Contains(r.stderr, "rpo init bash") {
		t.Errorf("cd: %d %q %q", r.code, r.stdout, r.stderr)
	}
}

func TestComplete(t *testing.T) {
	r := newRun(t)
	r.mkdir("github.com/halkn/dotfiles/.git")
	r.mkdir("github.com/halkn/rpo/.git")
	r.mkdir("github.com/other/rpo/.git")
	r.mkdir("dev.azure.com/org/project/repo/.git")
	cache := `{"version":1,"sources":{
		"github":{"repos":[
			{"source":"github","host":"github.com","path":"halkn/rpo"},
			{"source":"github","host":"github.com","path":"halkn/new"},
			{"source":"github","host":"github.com","path":"halkn/old","archived":true}]},
		"azure":{"repos":[{"source":"azure","host":"dev.azure.com","path":"org/halkn/new"}]}}}`
	if err := os.MkdirAll(r.cache+"/rpo", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.cache+"/rpo/remote.json", []byte(cache), 0o644); err != nil {
		t.Fatal(err)
	}
	r.env.AzureAvailable = func() bool { return true }

	cases := []struct {
		words string // separated by |
		want  []string
	}{
		{"c", []string{"cd", "completion", "create"}},
		{"nope|", nil},
		{"cd|", []string{"dotfiles", "halkn/rpo", "other/rpo", "repo"}},
		{"cd|DOT", []string{"dotfiles"}},
		{"cd|r", []string{"repo"}}, // two are named rpo
		{"cd|github.com/o", []string{"github.com/other/rpo"}},
		{"cd|dotfiles|", nil},
		{"get|", []string{"dev.azure.com/org/halkn/new", "halkn/new"}},
		{"get|-u|halkn/", []string{"halkn/dotfiles", "halkn/rpo"}},
		{"get|--", []string{"--help", "--update"}},
		{"setup|--dry-run|", []string{"halkn/dotfiles", "halkn/rpo", "other/rpo"}},
		{"remote|--source|", []string{"azure", "github"}},
		{"remote|", nil},
		{"create|", nil},
		{"init|", []string{"bash"}},
		{"completion|", []string{"bash", "zsh"}},
	}
	for _, c := range cases {
		r.run(append([]string{"__complete"}, strings.Split(c.words, "|")...)...)
		var got []string
		if r.stdout != "" {
			got = strings.Split(strings.TrimSuffix(r.stdout, "\n"), "\n")
		}
		if r.code != 0 || !slices.Equal(got, c.want) {
			t.Errorf("%s: %d %q, want %q", c.words, r.code, got, c.want)
		}
	}
}

func TestCompletionCoversEveryCommand(t *testing.T) {
	r := newRun(t)
	inUsage := map[string]bool{}
	for line := range strings.Lines(usage) {
		if strings.HasPrefix(line, "  ") && line[2] != ' ' {
			inUsage[strings.Fields(line)[0]] = true
		}
	}
	for _, c := range commands {
		if r.run(c.name, "--help"); r.code != 0 {
			t.Errorf("%s is completed but is not a command: %s", c.name, r.stderr)
		}
		if !inUsage[c.name] {
			t.Errorf("%s is completed but is not in the usage", c.name)
		}
		delete(inUsage, c.name)
	}
	if len(inUsage) > 0 {
		t.Errorf("in the usage but not completed: %v", inUsage)
	}
}
