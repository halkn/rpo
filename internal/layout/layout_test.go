package layout

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRoot(t *testing.T) {
	cases := []struct{ env, want string }{
		{"/tmp/repos", "/tmp/repos"},
		// A trailing slash must not double up where callers append to it.
		{"/tmp/repos/", "/tmp/repos"},
		{"~/repos", "/home/u/repos"},
		{"", "/home/u/repos"},
		{"/", "/"},
	}
	for _, c := range cases {
		got := Root(func(string) string { return c.env }, "/home/u")
		if got != c.want {
			t.Errorf("Root(%q) = %q, want %q", c.env, got, c.want)
		}
	}
}

func TestParse(t *testing.T) {
	cases := []struct {
		spec, rel, clone string
	}{
		{"halkn/dotfiles", "github.com/halkn/dotfiles", "https://github.com/halkn/dotfiles"},
		{"halkn/dotfiles/", "github.com/halkn/dotfiles", "https://github.com/halkn/dotfiles"},
		{"github.com/halkn/dotfiles", "github.com/halkn/dotfiles", "https://github.com/halkn/dotfiles"},
		{"git@github.com:halkn/dotfiles.git", "github.com/halkn/dotfiles", "git@github.com:halkn/dotfiles.git"},
		{"https://github.com/halkn/dotfiles", "github.com/halkn/dotfiles", "https://github.com/halkn/dotfiles"},
		{"https://github.com/halkn/dotfiles/", "github.com/halkn/dotfiles", "https://github.com/halkn/dotfiles"},
		{"https://github.com/halkn/dotfiles.git", "github.com/halkn/dotfiles", "https://github.com/halkn/dotfiles.git"},
		{"ssh://git@github.com:22/halkn/dotfiles.git", "github.com/halkn/dotfiles", "ssh://git@github.com:22/halkn/dotfiles.git"},
		{"https://dev.azure.com/org/project/_git/repo", "dev.azure.com/org/project/repo", "https://dev.azure.com/org/project/_git/repo"},
		{"https://org@dev.azure.com/org/project/_git/repo", "dev.azure.com/org/project/repo", "https://org@dev.azure.com/org/project/_git/repo"},
		{"dev.azure.com/org/project/_git/repo", "dev.azure.com/org/project/repo", "https://dev.azure.com/org/project/_git/repo"},
		// What `remote` prints for an Azure repository has to be something `get` takes back.
		{"dev.azure.com/org/project/repo", "dev.azure.com/org/project/repo", "https://dev.azure.com/org/project/_git/repo"},
		{"git@ssh.dev.azure.com:v3/org/project/repo", "dev.azure.com/org/project/repo", "git@ssh.dev.azure.com:v3/org/project/repo"},
		{"https://dev.azure.com/org/My%20Project/_git/repo", "dev.azure.com/org/My Project/repo", "https://dev.azure.com/org/My%20Project/_git/repo"},
		// The <host>/<path> form is the unescaped one `remote` prints.
		{"dev.azure.com/org/My Project/repo", "dev.azure.com/org/My Project/repo", "https://dev.azure.com/org/My%20Project/_git/repo"},
		// An escaped name lands where ghq puts it, whichever form spells it.
		{"git@ssh.dev.azure.com:v3/my%20org/My%20Project/my%20repo", "dev.azure.com/my org/My Project/my repo", "git@ssh.dev.azure.com:v3/my%20org/My%20Project/my%20repo"},
		{"ssh://git@ssh.dev.azure.com/v3/org/My%20Project/my%20repo", "dev.azure.com/org/My Project/my repo", "ssh://git@ssh.dev.azure.com/v3/org/My%20Project/my%20repo"},
		{"dev.azure.com/org/My%20Project/_git/my%20repo", "dev.azure.com/org/My Project/my repo", "https://dev.azure.com/org/My%20Project/_git/my%20repo"},
		{"dev.azure.com/org/My%20Project/my%20repo", "dev.azure.com/org/My Project/my repo", "https://dev.azure.com/org/My%20Project/_git/my%20repo"},
		{"my%20org/my%20repo", "github.com/my org/my repo", "https://github.com/my%20org/my%20repo"},
		// A % that starts no escape is part of the name.
		{"dev.azure.com/org/100%/repo", "dev.azure.com/org/100%/repo", "https://dev.azure.com/org/100%25/_git/repo"},
		// An @ in a name is not a credential, and what list prints for it has to
		// be something get takes back.
		{"https://host.example/~me@corp.example/repo", "host.example/~me@corp.example/repo", "https://host.example/~me@corp.example/repo"},
		{"host.example/~me@corp.example/repo", "host.example/~me@corp.example/repo", "https://host.example/~me@corp.example/repo"},
		{"https://org@dev.azure.com/org/proj/_git/app@2.0", "dev.azure.com/org/proj/app@2.0", "https://org@dev.azure.com/org/proj/_git/app@2.0"},
		{"git@ssh.dev.azure.com:v3/org/proj/app@2.0", "dev.azure.com/org/proj/app@2.0", "git@ssh.dev.azure.com:v3/org/proj/app@2.0"},
		{"https://[::1]/~me@corp.example/repo", "::1/~me@corp.example/repo", "https://[::1]/~me@corp.example/repo"},
		{"https://host.example:8443/My Project%40x/repo", "host.example/My Project@x/repo", "https://host.example:8443/My Project%40x/repo"},
		{"ssh://git@host.example:22/org/a@b.git", "host.example/org/a@b", "ssh://git@host.example:22/org/a@b.git"},
		{"ssh://git@host.example:22/~me%40corp.example/repo", "host.example/~me@corp.example/repo", "ssh://git@host.example:22/~me%40corp.example/repo"},
		{"git@host.example:org/a@b", "host.example/org/a@b", "git@host.example:org/a@b"},
		{"git@host.example:org/100%", "host.example/org/100%", "git@host.example:org/100%"},
		{"GitHub.com/halkn/Rpo", "github.com/halkn/Rpo", "https://GitHub.com/halkn/Rpo"},
		{"https://org.visualstudio.com/Proj/_git/repo", "dev.azure.com/org/Proj/repo", "https://org.visualstudio.com/Proj/_git/repo"},
		{"https://org.visualstudio.com/DefaultCollection/Proj/_git/repo", "dev.azure.com/org/Proj/repo", "https://org.visualstudio.com/DefaultCollection/Proj/_git/repo"},
		// The short form names a repository that shares its project's name, and
		// lands where `remote` lists that repository.
		{"https://dev.azure.com/org/_git/repo", "dev.azure.com/org/repo/repo", "https://dev.azure.com/org/_git/repo"},
		{"https://org@dev.azure.com/org/_git/repo", "dev.azure.com/org/repo/repo", "https://org@dev.azure.com/org/_git/repo"},
		{"dev.azure.com/org/_git/repo", "dev.azure.com/org/repo/repo", "https://dev.azure.com/org/_git/repo"},
		{"https://org.visualstudio.com/_git/repo", "dev.azure.com/org/repo/repo", "https://org.visualstudio.com/_git/repo"},
		{"https://org.visualstudio.com/DefaultCollection/_git/repo", "dev.azure.com/org/repo/repo", "https://org.visualstudio.com/DefaultCollection/_git/repo"},
	}
	for _, c := range cases {
		loc, err := Parse(c.spec)
		if err != nil {
			t.Errorf("Parse(%q): %v", c.spec, err)
			continue
		}
		if loc.Rel() != c.rel || loc.CloneURL != c.clone {
			t.Errorf("Parse(%q) = %q %q, want %q %q", c.spec, loc.Rel(), loc.CloneURL, c.rel, c.clone)
		}
	}
}

// A spec must never name a directory outside <root>/<host>/<path>.
func TestParseRefusesUnsafe(t *testing.T) {
	for _, spec := range []string{
		"halkn/..",
		"../etc",
		"https://github.com/halkn/../../etc",
		"https://github.com/halkn/./x",
		"git@github.com:../x",
		"git@github.com:halkn",
		"git@github.com:halkn/%2E%2E",
		"halkn/%2e%2e",
		"github.com/halkn/..%2F..%2Fx",
		"a/b/c", // three segments with no host to read
		"./x:y", // a local path, not an scp-like remote
		"https://github.com/halkn",
		`github.com/halkn\..\x/y`,
		"..:a/b",
		".:a/b",
		`h\..:a/b`,
		"https://github.com/a//b",
		"ext::sh -c touch% /tmp/x",
		"ftp://github.com/a/b",
		"file:///etc/x/y",
		"user:TOKEN@example.com/a/b",
		"user:TO/KEN@example.com/a/b",
		"me@example.com:TOKEN@example.com/a/b",
		"TOKEN@example.com/a/b",
		"TOKEN@example.com/a",
	} {
		if loc, err := Parse(spec); err == nil {
			t.Errorf("Parse(%q) = %q, want an error", spec, loc.Rel())
		}
	}
}

func TestDir(t *testing.T) {
	loc, _ := Parse("dev.azure.com/org/project/repo")
	if got := loc.Dir("/r"); got != "/r/dev.azure.com/org/project/repo" {
		t.Errorf("Dir = %q", got)
	}
}

func TestIsQualified(t *testing.T) {
	for spec, want := range map[string]bool{
		"name": false, "name/": false, "o/r": true, "git@h:o/r": true,
	} {
		if IsQualified(spec) != want {
			t.Errorf("IsQualified(%q) != %v", spec, want)
		}
	}
}

// Whatever get finds through a link, list and cd have to find too.
func TestListFollowsSymlinks(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	for _, d := range []string{
		filepath.Join(root, "github.com/me/real/.git"),
		filepath.Join(root, "dev.azure.com/org"),
		filepath.Join(other, "owner/rpo/.git"),
		filepath.Join(other, "project/repo/.git"),
		filepath.Join(other, "clone/.git"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{
		"github.com/halkn":          filepath.Join(other, "owner"),
		"dev.azure.com/org/project": filepath.Join(other, "project"),
		"github.com/me/linked":      filepath.Join(other, "clone"),
		"github.com/dead":           filepath.Join(other, "nowhere"),
		"github.com/file":           filepath.Join(other, "clone/.git/HEAD"),
		"github.com/me/loop":        root,
		"github.com/.hidden":        filepath.Join(other, "owner"),
	} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(other, "clone/.git/HEAD"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	want := []string{"dev.azure.com/org/project/repo", "github.com/halkn/rpo", "github.com/me/linked", "github.com/me/real"}
	got, err := List(root)
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("List = %q, %v, want %q", got, err, want)
	}
	for _, rel := range got {
		host, path, _ := strings.Cut(rel, "/")
		if _, ok := NewFinder(root).Find(Location{Host: host, Path: path}); !ok {
			t.Errorf("List has %s, but Find does not", rel)
		}
	}
}

func TestList(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{
		"github.com/halkn/dotfiles/.git",
		"github.com/halkn/git-fz/.git",
		"dev.azure.com/org/project/repo/.git",
		"github.com/halkn/not-a-clone",
		"github.com/.hidden/x/.git",
		// A submodule inside a clone is part of that clone.
		"github.com/halkn/dotfiles/sub/.git",
	} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A worktree or submodule carries .git as a file.
	if err := os.MkdirAll(filepath.Join(root, "github.com/halkn/wt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "github.com/halkn/wt/.git"), []byte("gitdir: x"), 0o644); err != nil {
		t.Fatal(err)
	}

	want := []string{"dev.azure.com/org/project/repo", "github.com/halkn/dotfiles", "github.com/halkn/git-fz", "github.com/halkn/wt"}
	if got, err := List(root); err != nil || !slices.Equal(got, want) {
		t.Errorf("List = %q, %v, want %q", got, err, want)
	}

	if got, err := List(filepath.Join(root, "nowhere")); err != nil || got != nil {
		t.Errorf("List(missing root) = %q, %v", got, err)
	}
}

// Only a case-sensitive file system holds these side by side, so this runs on
// Linux and not on a stock macOS.
func TestFindPassesOverDirectoriesWithoutAClone(t *testing.T) {
	probe := t.TempDir()
	if err := os.Mkdir(filepath.Join(probe, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(probe, "A")); err == nil {
		t.Skip("the file system is case-insensitive")
	}
	cases := []struct {
		name        string
		dirs, links []string
		want        string
	}{
		{"a link sorting first", []string{"halkn/Rpo/.git"}, []string{"halkn/RPO"}, "halkn/Rpo"},
		{"the spec's own spelling", []string{"halkn/rpo", "halkn/Rpo/.git"}, nil, "halkn/Rpo"},
		{"an owner", []string{"HALKN", "Halkn/rpo/.git", "halkn"}, nil, "Halkn/rpo"},
		{"an owner that is a link", []string{"halkn/rpo/.git"}, []string{"Halkn"}, "halkn/rpo"},
		{"two clones", []string{"halkn/RPO/.git", "halkn/rpo/.git"}, nil, "halkn/rpo"},
		{"no clone", []string{"halkn/RPO", "halkn/Rpo"}, nil, ""},
	}
	for _, c := range cases {
		root, empty := t.TempDir(), t.TempDir()
		host := filepath.Join(root, GitHubHost)
		for _, d := range c.dirs {
			if err := os.MkdirAll(filepath.Join(host, d), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		for _, l := range c.links {
			if err := os.Symlink(empty, filepath.Join(host, l)); err != nil {
				t.Fatal(err)
			}
		}
		want := ""
		if c.want != "" {
			want = filepath.Join(host, c.want)
		}
		got, ok := NewFinder(root).Find(Location{Host: GitHubHost, Path: "halkn/rpo"})
		if got != want || ok != (want != "") {
			t.Errorf("%s: Find = %q %v, want %q", c.name, got, ok, want)
		}
	}
}
