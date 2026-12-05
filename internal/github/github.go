// Package github is the GitHub REST API as rpo uses it: the caller's login and
// repositories, creating one, and the settings `setup` applies.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/halkn/rpo/internal/layout"
)

// Host is the only GitHub host rpo talks to. Fixed rather than read from gh's
// GH_HOST, because the layout and the ruleset are written for github.com.
const Host = layout.GitHubHost

type Client struct {
	rest *api.RESTClient
}

// New authenticates the way gh does, from GH_TOKEN, gh's config, or the
// keyring through `gh auth token`. rpo never stores or prints the token.
// transport is for tests; nil uses gh's own.
func New(transport http.RoundTripper) (*Client, error) {
	opts := api.ClientOptions{Host: Host, Transport: transport}
	if transport != nil {
		opts.AuthToken = "test"
	}
	rest, err := api.NewRESTClient(opts)
	if err != nil {
		return nil, fmt.Errorf("github: %w (run `gh auth login`)", err)
	}
	return &Client{rest: rest}, nil
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	if err := c.rest.DoWithContext(ctx, method, path, r, out); err != nil {
		return fmt.Errorf("github: %s %s: %w", method, path, err)
	}
	return nil
}

func (c *Client) Login(ctx context.Context) (string, error) {
	var u struct {
		Login string `json:"login"`
	}
	if err := c.do(ctx, http.MethodGet, "user", nil, &u); err != nil {
		return "", err
	}
	if u.Login == "" {
		return "", errors.New("github: could not resolve your login")
	}
	return u.Login, nil
}

type Repo struct {
	FullName      string    `json:"full_name"`
	Description   string    `json:"description"`
	Private       bool      `json:"private"`
	Archived      bool      `json:"archived"`
	Fork          bool      `json:"fork"`
	PushedAt      time.Time `json:"pushed_at"`
	CloneURL      string    `json:"clone_url"`
	DefaultBranch string    `json:"default_branch"`

	AllowAutoMerge      bool `json:"allow_auto_merge"`
	AllowUpdateBranch   bool `json:"allow_update_branch"`
	DeleteBranchOnMerge bool `json:"delete_branch_on_merge"`
	HasWiki             bool `json:"has_wiki"`
	HasProjects         bool `json:"has_projects"`

	SecurityAndAnalysis *struct {
		SecretScanning               *status `json:"secret_scanning"`
		SecretScanningPushProtection *status `json:"secret_scanning_push_protection"`
		DependabotSecurityUpdates    *status `json:"dependabot_security_updates"`
	} `json:"security_and_analysis"`
}

type status struct {
	Status string `json:"status"`
}

// OwnedRepos is affiliation=owner: the caller's own repositories, not those of
// the organizations they belong to.
func (c *Client) OwnedRepos(ctx context.Context) ([]Repo, error) {
	var all []Repo
	for page := 1; ; page++ {
		var batch []Repo
		path := fmt.Sprintf("user/repos?affiliation=owner&per_page=100&page=%d", page)
		if err := c.do(ctx, http.MethodGet, path, nil, &batch); err != nil {
			return nil, err
		}
		all = append(all, batch...)
		if len(batch) < 100 {
			return all, nil
		}
	}
}

func (c *Client) Repo(ctx context.Context, nwo string) (Repo, error) {
	var r Repo
	err := c.do(ctx, http.MethodGet, "repos/"+nwo, nil, &r)
	return r, err
}

// CreateRepo creates name under the caller's account. auto_init so that the
// default branch exists before the ruleset lands on it: the ruleset targets
// ~DEFAULT_BRANCH and carries no bypass actor, so a repository with no commit
// would refuse its owner's first push too.
func (c *Client) CreateRepo(ctx context.Context, name string, private bool) (Repo, error) {
	var r Repo
	body := map[string]any{"name": name, "private": private, "auto_init": true}
	err := c.do(ctx, http.MethodPost, "user/repos", body, &r)
	return r, err
}

var nameRE = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

// ValidName is a repository or owner name as GitHub keeps it. It also keeps
// `.` and `..` out of the API paths the writes in setup are sent to.
func ValidName(name string) bool {
	return nameRE.MatchString(name) && name != "." && name != ".."
}

// ValidNWO is <owner>/<repo>, each part a ValidName.
func ValidNWO(nwo string) bool {
	owner, repo, ok := strings.Cut(nwo, "/")
	return ok && ValidName(owner) && ValidName(repo)
}
