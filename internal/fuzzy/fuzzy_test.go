package fuzzy

import (
	"slices"
	"testing"
)

func TestRank(t *testing.T) {
	cases := map[string]struct {
		query string
		rels  []string
		want  []string
	}{
		"no query keeps the order": {
			"", []string{"github.com/h/b", "github.com/h/a"}, []string{"github.com/h/b", "github.com/h/a"},
		},
		"blank query keeps the order": {
			" ", []string{"github.com/h/b", "github.com/h/a"}, []string{"github.com/h/b", "github.com/h/a"},
		},
		"characters may be apart but stay in order": {
			"dtf", []string{"github.com/h/dotfiles", "github.com/h/fdt"}, []string{"github.com/h/dotfiles"},
		},
		"the whole name before a longer one": {
			"rpo", []string{"github.com/h/rpo-extra", "github.com/h/rpo"}, []string{"github.com/h/rpo", "github.com/h/rpo-extra"},
		},
		"the repository name before the owner": {
			"rpo", []string{"github.com/rpo/a", "github.com/halkn/rpo"}, []string{"github.com/halkn/rpo", "github.com/rpo/a"},
		},
		"adjacent characters before scattered ones": {
			"data", []string{"github.com/h/dxaxtxa", "github.com/h/mydata"}, []string{"github.com/h/mydata", "github.com/h/dxaxtxa"},
		},
		"initials of words before the middle of a word": {
			"gf", []string{"github.com/h/bigfoo", "github.com/h/git-fz"}, []string{"github.com/h/git-fz", "github.com/h/bigfoo"},
		},
		"the best occurrence counts, not the first": {
			"foo", []string{"github.com/h/f-xoxo", "github.com/h/fxoxo-foo"}, []string{"github.com/h/fxoxo-foo", "github.com/h/f-xoxo"},
		},
		"words in any order": {
			"rpo halkn", []string{"github.com/halkn/rpo", "github.com/other/rpo"}, []string{"github.com/halkn/rpo"},
		},
		"lower case ignores case": {
			"rpo", []string{"github.com/h/RPO"}, []string{"github.com/h/RPO"},
		},
		"upper case respects it": {
			"RPO", []string{"github.com/h/RPO", "github.com/h/rpo"}, []string{"github.com/h/RPO"},
		},
		"quoted is a substring": {
			"'dtf", []string{"github.com/h/dotfiles", "github.com/h/my-dtf"}, []string{"github.com/h/my-dtf"},
		},
		"quoted on both sides is a whole word": {
			"'rpo'", []string{"github.com/h/xrpo", "github.com/h/rpo-extra", "github.com/h/rpos"}, []string{"github.com/h/rpo-extra"},
		},
		"excluding a quoted term excludes fuzzily": {
			"!'dtf", []string{"github.com/h/dotfiles", "github.com/h/rpo"}, []string{"github.com/h/rpo"},
		},
		"anchored to the owner": {
			"^ha", []string{"github.com/halkn/a", "github.com/x/halkn"}, []string{"github.com/halkn/a"},
		},
		"anchored to the end": {
			"rpo$", []string{"github.com/h/rpo", "github.com/h/rpo-extra"}, []string{"github.com/h/rpo"},
		},
		"anchored to both": {
			"^h/rpo$", []string{"github.com/h/rpo", "github.com/hh/rpo", "github.com/h/rpo2"}, []string{"github.com/h/rpo"},
		},
		"excluded only, in the given order": {
			"!old", []string{"github.com/h/longer", "github.com/h/old", "github.com/h/a"}, []string{"github.com/h/longer", "github.com/h/a"},
		},
		"an operator still being typed does nothing": {
			"rpo !", []string{"github.com/h/rpo"}, []string{"github.com/h/rpo"},
		},
		"the shared host does not match": {
			"git", []string{"github.com/h/alpha", "github.com/h/git-fz"}, []string{"github.com/h/git-fz"},
		},
		"a host narrows, in the given order": {
			"github.com/h",
			[]string{"dev.azure.com/o/p/r", "github.com/h/longer", "github.com/h/a", "github.com/x/a"},
			[]string{"github.com/h/longer", "github.com/h/a"},
		},
		"a host does not rank a name that contains it": {
			"github.com", []string{"github.com/h/a", "github.com/h/my.github.com"}, []string{"github.com/h/a", "github.com/h/my.github.com"},
		},
		"a host narrows other words": {
			"dev.azure app", []string{"dev.azure.com/o/p/app", "github.com/h/app"}, []string{"dev.azure.com/o/p/app"},
		},
		"a host can be excluded": {
			"!github.com app", []string{"dev.azure.com/o/p/app", "github.com/h/app"}, []string{"dev.azure.com/o/p/app"},
		},
		"a full name anchored to its end": {
			"github.com/h/rpo$", []string{"github.com/h/rpo", "github.com/h/rpo-extra"}, []string{"github.com/h/rpo"},
		},
		"names outside ASCII": {
			"レポ",
			[]string{"dev.azure.com/o/p/レ-ポ", "dev.azure.com/o/p/レポ", "dev.azure.com/o/p/ポレ"},
			[]string{"dev.azure.com/o/p/レポ", "dev.azure.com/o/p/レ-ポ"},
		},
		"nothing": {"zzz", []string{"github.com/h/a"}, nil},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var got []string
			for _, i := range Rank(c.query, c.rels) {
				got = append(got, c.rels[i])
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("Rank(%q) = %q, want %q", c.query, got, c.want)
			}
		})
	}
}
