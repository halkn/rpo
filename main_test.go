package main

import (
	"os"
	"strings"
	"testing"
)

// Tools are pinned in tools.mod so that they never move the versions rpo
// itself is built with, and golangci-lint is not run through `go tool` at all.
func TestToolsStayInTheirPlace(t *testing.T) {
	for file, refuse := range map[string]struct{ word, fix string }{
		"go.mod":    {"tool", "add it with `go get -modfile=tools.mod -tool <module>@<version>` instead"},
		"tools.mod": {"github.com/golangci/golangci-lint", "use the prebuilt binary; CI's version is .golangci-lint-version"},
	} {
		b, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for line := range strings.Lines(string(b)) {
			for _, f := range strings.Fields(line) {
				if f == refuse.word || strings.HasPrefix(f, refuse.word+"/") {
					t.Errorf("%s: %s: %s", file, strings.TrimSpace(line), refuse.fix)
				}
			}
		}
	}
}
