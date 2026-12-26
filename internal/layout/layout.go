// Package layout is where a clone lands under the root and how a spec names it:
//
//	<root>/<host>/<owner>/<repo>
//	<root>/<host>/<org>/<project>/<repo>    (Azure DevOps)
package layout

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
)

const (
	// GitHubHost is where an <owner>/<repo> spec resolves.
	GitHubHost = "github.com"
	azureHost  = "dev.azure.com"
	azureSSH   = "ssh.dev.azure.com"
)

// Root reads $REPO_ROOT. A leading ~ is expanded because a value written in a
// shell profile with quotes reaches here as a literal character.
func Root(getenv func(string) string, home string) string {
	root := getenv("REPO_ROOT")
	if root == "" {
		root = "~/repos"
	}
	if root == "~" || strings.HasPrefix(root, "~/") {
		root = home + root[1:]
	}
	if trimmed := strings.TrimRight(root, "/"); trimmed != "" {
		return trimmed
	}
	return root
}

// Location is a repository as the layout names it. Path is <owner>/<repo>, or
// <org>/<project>/<repo> on Azure DevOps.
type Location struct {
	Host     string
	Path     string
	CloneURL string
}

// Rel is the location relative to the root, which is also how `list` and
// `remote` print it.
func (l Location) Rel() string { return l.Host + "/" + l.Path }

// Dir is the clone's directory under root.
func (l Location) Dir(root string) string {
	return filepath.Join(append([]string{root, l.Host}, strings.Split(l.Path, "/")...)...)
}

// IsQualified reports whether spec already names an owner or a host. A bare
// name is one of the caller's own repositories and needs a login to resolve.
func IsQualified(spec string) bool {
	return strings.ContainsAny(strings.TrimRight(spec, "/"), "/:")
}

// Parse reads a qualified spec: <owner>/<repo>, <host>/<path>, a URL, or the
// scp-like form git accepts. A URL or scp-like spec is cloned from as given,
// so an ssh remote stays ssh rather than being rewritten to https. Names are
// unescaped in every form, as ghq does, so that My%20Project and "My Project"
// land in one place; the forms with no URL of their own are escaped again when
// the clone URL is built.
func Parse(spec string) (Location, error) {
	// A trailing slash would otherwise make <owner>/<repo>/ look like the
	// three-segment form and drop the host.
	s := strings.TrimRight(spec, "/")
	var host, path, clone string
	switch {
	case strings.Contains(s, "://"):
		u, err := url.Parse(s)
		if err != nil {
			// err quotes the URL, or the part of it that did not parse.
			return Location{}, errors.New("cannot read the repository as a URL")
		}
		if !allowedSchemes[u.Scheme] {
			return Location{}, fmt.Errorf("%q: unsupported scheme %q", Redact(spec), u.Scheme)
		}
		// The part of a password before an unescaped / reads as a port. The path
		// is taken from s, since u may have undone a %40 in it.
		_, afterScheme, _ := strings.Cut(s, "://")
		_, rest, _ := strings.Cut(afterScheme, "/")
		hasPort := u.Port() != "" || strings.HasSuffix(u.Host, ":")
		if strings.Contains(u.RawQuery+u.Fragment, "@") || (hasPort && hidesUserinfo(rest)) {
			return Location{}, errUserinfo
		}
		host, path, clone = u.Hostname(), u.Path, s
	case strings.Contains(s, ":"):
		before, after, _ := strings.Cut(s, ":")
		// `::` is git's remote-helper syntax (ext::<command>), which runs a
		// command rather than naming a host.
		if strings.Contains(before, "/") || strings.HasPrefix(after, ":") {
			return Location{}, fmt.Errorf("cannot tell the host of %q", Redact(spec))
		}
		// With no user name, <host>:<org>/<name with an @> cannot be told from
		// <user>:<token with a />@<host>, so it is refused too.
		i := strings.LastIndex(before, "@")
		if hidesUserinfo(after) || (i < 0 && strings.Contains(after, "@")) {
			return Location{}, errUserinfo
		}
		before = before[i+1:]
		host, path, clone = before, unescape(after), s
	default:
		s = unescape(s)
		segs := strings.Split(s, "/")
		switch {
		case strings.Contains(segs[0], "@"):
			return Location{}, errUserinfo
		case len(segs) == 2:
			host, path = GitHubHost, s
			clone = httpsURL(GitHubHost, segs)
		case len(segs) > 2 && strings.Contains(segs[0], "."):
			host, path = segs[0], strings.Join(segs[1:], "/")
			clone = httpsURL(host, segs[1:])
			// `remote` prints Azure repositories without the `_git` segment, and
			// what it prints has to be something `get` takes back.
			if strings.EqualFold(host, azureHost) && len(segs) == 4 && segs[2] != "_git" {
				clone = httpsURL(host, []string{segs[1], segs[2], "_git", segs[3]})
			}
		default:
			return Location{}, fmt.Errorf("cannot tell the host of %q", Redact(spec))
		}
	}
	loc, err := normalize(host, path)
	if err != nil {
		return Location{}, fmt.Errorf("%q: %w", Redact(spec), err)
	}
	loc.CloneURL = clone
	return loc, nil
}

// errUserinfo refuses a spec that may have a credential in its path. It does not
// quote the spec.
var errUserinfo = errors.New("cannot tell a user name or token from the path: use a URL starting with https://, and write / in the password as %2F and @ in the path as %40")

// hidesUserinfo reports whether path may be the end of a <user>:<token>@ and
// the host and path after it, as when the https:// is missing or a / in the
// token was taken for the end of the host. Read as a path, the token would
// become part of the clone's directory, and git prints that. An @ in the last
// of several elements is part of the repository's name, as in org/app@2.0: a
// host there would have no repository after it.
func hidesUserinfo(path string) bool {
	before, after, found := strings.Cut(path, "@")
	return found && (!strings.Contains(before, "/") || strings.Contains(after, "/"))
}

// allowedSchemes are the transports a hosting service hands out. Anything else
// (file, ext, a remote helper) is not a repository this layout can name.
var allowedSchemes = map[string]bool{"https": true, "http": true, "ssh": true, "git": true}

// unescape leaves s as it is when it is not validly escaped: `remote` prints
// names unescaped, and one with a plain % in it still has to work in `get`. A
// name that contains an escape literally, such as a%20b, cannot be given this way.
func unescape(s string) string {
	if u, err := url.PathUnescape(s); err == nil {
		return u
	}
	return s
}

func httpsURL(host string, segs []string) string {
	escaped := make([]string, len(segs))
	for i, seg := range segs {
		escaped[i] = url.PathEscape(seg)
	}
	return "https://" + host + "/" + strings.Join(escaped, "/")
}

// Redact is spec without the parts that can carry a credential, for messages:
// a URL's userinfo, query and fragment, and in the other forms whatever comes
// before the last @. A URL that does not parse, or still has an @ because an
// unescaped /, ? or # ended its userinfo early, is not shown at all.
func Redact(spec string) string {
	if !strings.Contains(spec, "://") {
		if i := strings.LastIndex(spec, "@"); i >= 0 {
			return "***" + spec[i:]
		}
		return spec
	}
	const hidden = "(URL not shown)"
	u, err := url.Parse(spec)
	if err != nil {
		return hidden
	}
	u.User = nil
	if strings.Contains(u.String(), "@") {
		return hidden
	}
	u.RawQuery, u.Fragment = "", ""
	return u.String()
}

// normalize turns a host and a path into the layout's form and refuses what
// would land outside it: a host with a separator, and `.` or `..` in the path,
// would make the clone directory something other than <root>/<host>/<path>.
// Its errors quote neither, since part of a credential in a malformed spec can
// be read as one of them.
//
// The host is lowercased, since DNS names are case-insensitive and the same
// repository must not land in two places. The path keeps its case: changing
// it would move existing clones, and Find matches it case-insensitively.
func normalize(host, path string) (Location, error) {
	host = strings.ToLower(host)
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	segs := strings.Split(path, "/")
	// Azure DevOps ssh remotes are ssh.dev.azure.com:v3/<org>/<project>/<repo>;
	// they land where the https remote of the same repository does.
	if host == azureSSH && len(segs) == 4 && segs[0] == "v3" {
		host, segs = azureHost, segs[1:]
	}
	// The pre-2018 Azure DevOps URLs, <org>.visualstudio.com/[DefaultCollection/]
	// <project>/_git/<repo>, also land where the dev.azure.com URL does.
	if org, ok := strings.CutSuffix(host, ".visualstudio.com"); ok && org != "" && !strings.Contains(org, ".") {
		if len(segs) >= 3 && strings.EqualFold(segs[0], "DefaultCollection") {
			segs = segs[1:]
		}
		switch {
		case len(segs) == 3 && segs[1] == "_git":
			host, segs = azureHost, []string{org, segs[0], segs[2]}
		case len(segs) == 2 && segs[0] == "_git":
			host, segs = azureHost, []string{org, segs[1], segs[1]}
		}
	}
	// <org>/_git/<repo> leaves out the project, which Azure DevOps allows when
	// it has the repository's name; `remote` lists it with the project.
	if host == azureHost && len(segs) == 3 && segs[1] == "_git" {
		segs = []string{segs[0], segs[2], segs[2]}
	}
	// Azure DevOps spells the repository behind a `_git` segment, which is not
	// part of the layout on disk.
	if len(segs) == 4 && segs[2] == "_git" {
		segs = []string{segs[0], segs[1], segs[3]}
	}
	if host == "" || host == "." || host == ".." || strings.ContainsAny(host, `/\`) {
		return Location{}, errors.New("unsafe or empty host")
	}
	if len(segs) < 2 {
		return Location{}, errors.New("expected at least <owner>/<repo>")
	}
	for _, seg := range segs {
		if seg == "" || seg == "." || seg == ".." || strings.Contains(seg, `\`) {
			return Location{}, errors.New("unsafe or empty path segment")
		}
	}
	return Location{Host: host, Path: strings.Join(segs, "/")}, nil
}

// Finder looks for clones under root. It reads each directory once however many
// repositories are looked for, so one is made per question and not kept: a
// clone made after it has read a directory is not seen. Not safe for
// concurrent use.
type Finder struct {
	root    string
	entries map[string][]os.DirEntry
}

func NewFinder(root string) *Finder {
	return &Finder{root: root, entries: map[string][]os.DirEntry{}}
}

// readDir is empty for a directory that cannot be read: nothing is found there.
func (f *Finder) readDir(dir string) []os.DirEntry {
	entries, ok := f.entries[dir]
	if !ok {
		if read, err := os.ReadDir(dir); err == nil {
			entries = read
		}
		f.entries[dir] = entries
	}
	return entries
}

// Find returns the directory loc is cloned in under the root, spelled as it is on
// disk. A directory differing only in case counts: GitHub and Azure DevOps
// names are case-insensitive, and macOS file systems are too, so without this
// `get Halkn/Rpo` would clone a second copy on Linux only, and `remote
// --missing` would answer differently per OS. Each level is read rather than
// stat'ed, since on macOS a stat of the spec's own spelling succeeds and would
// hand that spelling back. Where several directories match, the spec's own
// spelling goes first, but one that leads to no clone does not hide another
// that does.
func (f *Finder) Find(l Location) (string, bool) {
	return f.find(f.root, append([]string{l.Host}, strings.Split(l.Path, "/")...))
}

func (f *Finder) find(dir string, segs []string) (string, bool) {
	if len(segs) == 0 {
		return dir, IsCloned(dir)
	}
	var names []string
	for _, e := range f.readDir(dir) {
		switch {
		case e.Name() == segs[0]:
			names = append([]string{e.Name()}, names...)
		case strings.EqualFold(e.Name(), segs[0]):
			names = append(names, e.Name())
		}
	}
	for _, name := range names {
		if found, ok := f.find(filepath.Join(dir, name), segs[1:]); ok {
			return found, true
		}
	}
	return "", false
}

// IsCloned is the test both `list` and `get` use: the .git is what says a clone
// is there, since an interrupted clone leaves a directory behind.
func IsCloned(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// List walks the two depths the layout has rather than starting a git process
// per candidate. A directory starting with a dot is listed when it is a clone
// (.github) but not searched for more. A symlinked directory is searched, as
// Find does, so a clone is listed under each of its paths; the depth limit is
// what ends a link that leads back up. The order is bytewise so it does not
// depend on the locale.
func List(root string) ([]string, error) {
	var rels []string
	var walk func(rel string, depth int) error
	walk = func(rel string, depth int) error {
		entries, err := os.ReadDir(filepath.Join(root, rel))
		// Only the root itself is worth failing over; an unreadable directory
		// below it is simply not a clone.
		if err != nil {
			if depth == 0 && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			return nil
		}
		for _, e := range entries {
			child := e.Name()
			if rel != "" {
				child = rel + "/" + e.Name()
			}
			if depth+1 >= 3 && IsCloned(filepath.Join(root, child)) {
				// A clone's own subdirectories are its contents, not more
				// clones.
				rels = append(rels, child)
				continue
			}
			// Checked after IsCloned: a clone can be a symlink or be named
			// .github, and Find sees both.
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			if depth+1 < 4 && leadsToDir(e, filepath.Join(root, child)) {
				if err := walk(child, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk("", 0); err != nil {
		return nil, err
	}
	sort.Strings(rels)
	return rels, nil
}

// Distinct is rels with one path for each directory: symlinks can give a clone
// several, and a name that means only that clone is not ambiguous. The path
// with no symlink in it is the one kept, or else the first. Directories are
// compared, not resolved paths, since a link may spell its target in another
// case.
func Distinct(root string, rels []string) []string {
	if len(rels) < 2 {
		return rels
	}
	realRoot, _ := filepath.EvalSymlinks(root)
	var out []string
	var dirs []os.FileInfo
	for _, rel := range rels {
		path := filepath.Join(root, rel)
		fi, err := os.Stat(path)
		if err != nil {
			continue
		}
		i := slices.IndexFunc(dirs, func(d os.FileInfo) bool { return os.SameFile(d, fi) })
		if i < 0 {
			out, dirs = append(out, rel), append(dirs, fi)
			continue
		}
		if resolved, err := filepath.EvalSymlinks(path); err == nil && resolved == filepath.Join(realRoot, rel) {
			out[i] = rel
		}
	}
	return out
}

// leadsToDir stats only a symlink, since the entry already answers for the rest.
func leadsToDir(e os.DirEntry, path string) bool {
	if e.Type()&fs.ModeSymlink == 0 {
		return e.IsDir()
	}
	fi, err := os.Stat(path)
	return err == nil && fi.IsDir()
}
