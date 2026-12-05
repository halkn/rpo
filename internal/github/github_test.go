package github

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/halkn/rpo/internal/github/githubtest"
)

func newClient(t *testing.T) (*Client, *githubtest.Server) {
	t.Helper()
	srv := githubtest.New(t)
	c, err := New(srv.Transport())
	if err != nil {
		t.Fatal(err)
	}
	return c, srv
}

func TestOwnedReposPages(t *testing.T) {
	c, srv := newClient(t)
	var page1 []string
	for i := range 100 {
		page1 = append(page1, fmt.Sprintf(`{"full_name":"halkn/r%d"}`, i))
	}
	srv.On("GET user/repos?affiliation=owner&per_page=100&page=1", 200, "["+strings.Join(page1, ",")+"]")
	srv.On("GET user/repos?affiliation=owner&per_page=100&page=2", 200, `[{"full_name":"halkn/last"}]`)
	repos, err := c.OwnedRepos(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(repos) != 101 || repos[100].FullName != "halkn/last" {
		t.Errorf("got %d repos", len(repos))
	}
}

func TestCreateRepoAsksForAnInitialCommit(t *testing.T) {
	c, srv := newClient(t)
	srv.On("POST user/repos", 201, `{"full_name":"halkn/x","clone_url":"https://github.com/halkn/x.git"}`)
	if _, err := c.CreateRepo(context.Background(), "x", true); err != nil {
		t.Fatal(err)
	}
	want := `POST user/repos {"auto_init":true,"name":"x","private":true}`
	if got := srv.Calls(); !slices.Equal(got, []string{want}) {
		t.Errorf("calls = %q", got)
	}
}

// The properties that make the ruleset a guard rather than a formality have
// to survive edits to the payload.
func TestRuleset(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteRuleset(&buf); err != nil {
		t.Fatal(err)
	}
	var rs struct {
		Name         string `json:"name"`
		Enforcement  string `json:"enforcement"`
		BypassActors []any  `json:"bypass_actors"`
		Conditions   struct {
			RefName struct {
				Include []string `json:"include"`
			} `json:"ref_name"`
		} `json:"conditions"`
		Rules []struct {
			Type       string `json:"type"`
			Parameters struct {
				Count   *int     `json:"required_approving_review_count"`
				Methods []string `json:"allowed_merge_methods"`
			} `json:"parameters"`
		} `json:"rules"`
	}
	if err := json.Unmarshal(buf.Bytes(), &rs); err != nil {
		t.Fatal(err)
	}
	if rs.Name != RulesetName || rs.Enforcement != "active" || len(rs.BypassActors) != 0 {
		t.Errorf("name/enforcement/bypass = %q %q %d", rs.Name, rs.Enforcement, len(rs.BypassActors))
	}
	if !slices.Equal(rs.Conditions.RefName.Include, []string{"~DEFAULT_BRANCH"}) {
		t.Errorf("include = %q", rs.Conditions.RefName.Include)
	}
	var types []string
	for _, r := range rs.Rules {
		types = append(types, r.Type)
		if r.Type == "pull_request" {
			// A lone owner cannot approve their own pull request, so any count
			// above zero would lock the repository rather than guard it.
			if r.Parameters.Count == nil || *r.Parameters.Count != 0 {
				t.Errorf("approval count = %v", r.Parameters.Count)
			}
			m := slices.Sorted(slices.Values(r.Parameters.Methods))
			if !slices.Equal(m, []string{"merge", "rebase", "squash"}) {
				t.Errorf("merge methods = %q", m)
			}
		}
	}
	slices.Sort(types)
	if !slices.Equal(types, []string{"deletion", "non_fast_forward", "pull_request"}) {
		t.Errorf("rules = %q", types)
	}
}

func TestApplyPublicUpdatesTheRulesetByName(t *testing.T) {
	c, srv := newClient(t)
	srv.On("GET repos/halkn/x/rulesets?includes_parents=false&per_page=100", 200, `[{"id":7,"name":"main"},{"id":8,"name":"ci"}]`)
	srv.On("PUT repos/halkn/x/rulesets/7", 200, `{}`)
	srv.On("PATCH repos/halkn/x", 200, `{}`)
	srv.On("PUT repos/halkn/x/vulnerability-alerts", 204, ``)
	srv.On("PUT repos/halkn/x/automated-security-fixes", 204, ``)
	if err := c.Apply(context.Background(), "halkn/x", false); err != nil {
		t.Fatal(err)
	}
	got := lines(srv.Calls())
	want := []string{
		"GET repos/halkn/x/rulesets?includes_parents=false&per_page=100",
		"PUT repos/halkn/x/rulesets/7",
		"PATCH repos/halkn/x", // secret scanning
		"PATCH repos/halkn/x", // merge settings
		"PUT repos/halkn/x/vulnerability-alerts",
		"PUT repos/halkn/x/automated-security-fixes",
	}
	if !slices.Equal(got, want) {
		t.Errorf("calls =\n%s", strings.Join(got, "\n"))
	}
}

func TestApplyPublicCreatesAMissingRuleset(t *testing.T) {
	c, srv := newClient(t)
	srv.On("GET repos/halkn/x/rulesets?includes_parents=false&per_page=100", 200, `[]`)
	srv.On("POST repos/halkn/x/rulesets", 201, `{}`)
	srv.On("PATCH repos/halkn/x", 200, `{}`)
	srv.On("PUT repos/halkn/x/vulnerability-alerts", 204, ``)
	srv.On("PUT repos/halkn/x/automated-security-fixes", 204, ``)
	if err := c.Apply(context.Background(), "halkn/x", false); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(lines(srv.Calls()), "POST repos/halkn/x/rulesets") {
		t.Errorf("calls = %q", srv.Calls())
	}
}

// GitHub Free enforces neither on a private repository, so they are not sent.
func TestApplyPrivateSkipsRulesetAndSecretScanning(t *testing.T) {
	c, srv := newClient(t)
	srv.On("PATCH repos/halkn/x", 200, `{}`)
	srv.On("PUT repos/halkn/x/vulnerability-alerts", 204, ``)
	srv.On("PUT repos/halkn/x/automated-security-fixes", 204, ``)
	if err := c.Apply(context.Background(), "halkn/x", true); err != nil {
		t.Fatal(err)
	}
	for _, call := range srv.Calls() {
		if strings.Contains(call, "rulesets") || strings.Contains(call, "secret_scanning") {
			t.Errorf("unexpected call on a private repository: %s", call)
		}
	}
}

// What is skipped follows Skipped alone, so a paid plan only edits the list.
func TestApplyPrivateSendsWhatSkippedLeavesOut(t *testing.T) {
	saved := Skipped
	Skipped = []string{"secret scanning"}
	t.Cleanup(func() { Skipped = saved })
	c, srv := newClient(t)
	srv.On("GET repos/halkn/x/rulesets?includes_parents=false&per_page=100", 200, `[]`)
	srv.On("POST repos/halkn/x/rulesets", 201, `{}`)
	srv.On("PATCH repos/halkn/x", 200, `{}`)
	srv.On("PUT repos/halkn/x/vulnerability-alerts", 204, ``)
	srv.On("PUT repos/halkn/x/automated-security-fixes", 204, ``)
	if err := c.Apply(context.Background(), "halkn/x", true); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(lines(srv.Calls()), "POST repos/halkn/x/rulesets") {
		t.Errorf("ruleset not sent: %q", lines(srv.Calls()))
	}
	for _, call := range srv.Calls() {
		if strings.Contains(call, "secret_scanning") {
			t.Errorf("unexpected call: %s", call)
		}
	}
}

// A refused group does not stop the ones after it.
func TestApplyKeepsGoingAfterAFailure(t *testing.T) {
	c, srv := newClient(t)
	srv.On("GET repos/halkn/x/rulesets?includes_parents=false&per_page=100", 403, `{"message":"no"}`)
	srv.On("PATCH repos/halkn/x", 200, `{}`)
	srv.On("PUT repos/halkn/x/vulnerability-alerts", 204, ``)
	srv.On("PUT repos/halkn/x/automated-security-fixes", 204, ``)
	err := c.Apply(context.Background(), "halkn/x", false)
	if err == nil {
		t.Fatal("expected an error")
	}
	if !slices.Contains(lines(srv.Calls()), "PUT repos/halkn/x/automated-security-fixes") {
		t.Errorf("calls = %q", srv.Calls())
	}
}

func TestReportPrivate(t *testing.T) {
	c, srv := newClient(t)
	srv.On("GET repos/halkn/x", 200, `{"full_name":"halkn/x","private":true,"default_branch":"main"}`)
	var buf bytes.Buffer
	if err := c.Report(context.Background(), &buf, "halkn/x"); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	for _, want := range []string{"halkn/x (private)", "skipped (private)", "ruleset, secret scanning"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
}

func lines(calls []string) []string {
	out := make([]string, len(calls))
	for i, c := range calls {
		out[i], _, _ = strings.Cut(c, " {")
	}
	return out
}
