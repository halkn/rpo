// Package azure lists Azure DevOps repositories through az. az keeps the
// credentials and resolves the organization; rpo only reads its JSON.
package azure

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
)

type Repo struct {
	Name       string `json:"name"`
	RemoteURL  string `json:"remoteUrl"`
	IsDisabled bool   `json:"isDisabled"`
	Project    struct {
		Name       string `json:"name"`
		Visibility string `json:"visibility"`
	} `json:"project"`
}

// Available reports whether az is on PATH. Without it Azure DevOps is not a
// source at all, rather than a failing one.
func Available() bool {
	_, err := exec.LookPath("az")
	return err == nil
}

// --detect false everywhere: by default the extension reads the organization
// off the git remote of the working directory, so a listing run inside one
// Azure clone would silently switch to that clone's organization.
func az(ctx context.Context, args ...string) ([]byte, error) {
	what := "az " + strings.Join(args, " ")
	cmd := exec.CommandContext(ctx, "az", append(args, "--detect", "false", "--output", "json")...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("%s: %s", what, msg)
	}
	return stdout.Bytes(), nil
}

// projects pages with the continuation token. The organization is left to az's
// configured default (`az devops configure --defaults organization=...`), and
// every project in it is listed rather than the configured default project
// alone, which would hide the repositories of the others.
func projects(ctx context.Context) ([]string, error) {
	var names []string
	token := ""
	for {
		args := []string{"devops", "project", "list", "--state-filter", "wellFormed"}
		if token != "" {
			args = append(args, "--continuation-token", token)
		}
		out, err := az(ctx, args...)
		if err != nil {
			return nil, err
		}
		var page struct {
			Value []struct {
				Name string `json:"name"`
			} `json:"value"`
			ContinuationToken *string `json:"continuationToken"`
		}
		if err := json.Unmarshal(out, &page); err != nil {
			return nil, fmt.Errorf("az devops project list: %w", err)
		}
		for _, p := range page.Value {
			names = append(names, p.Name)
		}
		if page.ContinuationToken == nil || *page.ContinuationToken == "" || *page.ContinuationToken == token {
			return names, nil
		}
		token = *page.ContinuationToken
	}
}

// parallel bounds how many az processes run at once; each is a Python start-up.
const parallel = 8

// List returns the enabled repositories of every project in the default
// organization.
func List(ctx context.Context) ([]Repo, error) {
	names, err := projects(ctx)
	if err != nil {
		return nil, explain(ctx, err)
	}
	results := make([][]Repo, len(names))
	errs := make([]error, len(names))
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			out, err := az(ctx, "repos", "list", "--project", name)
			if err != nil {
				errs[i] = err
				return
			}
			if err := json.Unmarshal(out, &results[i]); err != nil {
				errs[i] = fmt.Errorf("az repos list --project %s: %w", name, err)
			}
		})
	}
	wg.Wait()
	var repos []Repo
	for _, rs := range results {
		for _, r := range rs {
			if !r.IsDisabled {
				repos = append(repos, r)
			}
		}
	}
	return repos, errors.Join(errs...)
}

// explain turns the most likely first-run failure into its fix. It is asked
// only after a failure, so a working setup pays for no extra az start-up.
func explain(ctx context.Context, err error) error {
	if exec.CommandContext(ctx, "az", "extension", "show", "--name", "azure-devops", "--output", "none").Run() != nil {
		return fmt.Errorf("%w\nthe azure-devops extension of az is not installed: az extension add --name azure-devops", err)
	}
	return err
}
