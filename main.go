// rpo keeps local clones under $REPO_ROOT in a <host>/<path> layout and
// applies the GitHub-side settings they are meant to carry.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"runtime/debug"

	"golang.org/x/term"

	"github.com/halkn/rpo/internal/azure"
	"github.com/halkn/rpo/internal/cli"
	"github.com/halkn/rpo/internal/github"
)

func main() {
	// Without a home, the root and the cache would fall back to paths relative
	// to wherever rpo was started.
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "rpo: %v\n", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Run(ctx, os.Args[1:], cli.Env{
		Stdin:            os.Stdin,
		Stdout:           os.Stdout,
		Stderr:           os.Stderr,
		Getenv:           os.Getenv,
		Home:             home,
		Version:          version(),
		GitHub:           func() (*github.Client, error) { return github.New(nil) },
		AzureAvailable:   azure.Available,
		Terminal:         terminal,
		StdoutIsTerminal: func() bool { return term.IsTerminal(int(os.Stdout.Fd())) },
	})
	stop()
	os.Exit(code)
}

// version is the one go build records from the git tag, so a release needs no
// -ldflags and a build between tags says which commit it is.
func version() string {
	info, ok := debug.ReadBuildInfo()
	// Empty when built from a file, as in go build main.go.
	if !ok || info.Main.Version == "" {
		return "(unknown)"
	}
	return info.Main.Version
}

// terminal is the picker's screen. stdin and stderr have to be a terminal,
// which leaves stdout free to be captured by $(...); the picker itself draws
// on /dev/tty.
func terminal() (*os.File, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stderr.Fd())) {
		return nil, nil
	}
	return os.OpenFile("/dev/tty", os.O_RDWR, 0)
}
