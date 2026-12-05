package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
)

// RulesetName is how the ruleset to update is found. If the payload stopped
// carrying it, the next run would create a second, overlapping ruleset instead
// of updating the one that is there.
const RulesetName = "main"

// Ruleset is what `setup` installs on the default branch.
//
// bypass_actors is empty on purpose. An agent runs under the same ssh key and
// gh token as the person who started it, so an admin bypass would be a bypass
// for both; an exception has to be a deliberate visit to the web UI. The
// approval count is 0 because a lone owner cannot approve their own pull
// request: what is enforced is that a change arrives as one.
//
// Not included: required_linear_history, which contradicts the merge commits
// these repositories carry, and required_status_checks, which needs a check to
// name. A repository that requires a check keeps it in a ruleset of its own:
// setup replaces this one whole with PUT, so a rule added here by hand would
// vanish on the next run.
func Ruleset() map[string]any {
	return map[string]any{
		"name":          RulesetName,
		"target":        "branch",
		"enforcement":   "active",
		"bypass_actors": []any{},
		"conditions": map[string]any{
			"ref_name": map[string]any{"include": []string{"~DEFAULT_BRANCH"}, "exclude": []string{}},
		},
		"rules": []any{
			map[string]any{"type": "deletion"},
			map[string]any{"type": "non_fast_forward"},
			map[string]any{
				"type": "pull_request",
				"parameters": map[string]any{
					"required_approving_review_count":   0,
					"dismiss_stale_reviews_on_push":     false,
					"require_code_owner_review":         false,
					"require_last_push_approval":        false,
					"required_review_thread_resolution": false,
					"allowed_merge_methods":             []string{"merge", "squash", "rebase"},
				},
			},
		},
	}
}

func WriteRuleset(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(Ruleset())
}

type ruleset struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	Enforcement  string `json:"enforcement"`
	BypassActors []any  `json:"bypass_actors"`
	Rules        []struct {
		Type string `json:"type"`
	} `json:"rules"`
}

// findRuleset passes includes_parents=false: the default mixes in organization
// and enterprise rulesets, whose ids belong to another owner. Updating one is
// refused, and the repository would be left with no ruleset of its own.
func (c *Client) rulesetID(ctx context.Context, nwo string) (int64, bool, error) {
	var list []ruleset
	path := "repos/" + nwo + "/rulesets?includes_parents=false&per_page=100"
	if err := c.do(ctx, http.MethodGet, path, nil, &list); err != nil {
		return 0, false, err
	}
	for _, r := range list {
		if r.Name == RulesetName {
			return r.ID, true, nil
		}
	}
	return 0, false, nil
}

// findRuleset reads the whole ruleset: the listing leaves out its rules.
func (c *Client) findRuleset(ctx context.Context, nwo string) (*ruleset, error) {
	id, ok, err := c.rulesetID(ctx, nwo)
	if err != nil || !ok {
		return nil, err
	}
	var full ruleset
	if err := c.do(ctx, http.MethodGet, fmt.Sprintf("repos/%s/rulesets/%d", nwo, id), nil, &full); err != nil {
		return nil, err
	}
	return &full, nil
}

func (c *Client) applyRuleset(ctx context.Context, nwo string) error {
	id, ok, err := c.rulesetID(ctx, nwo)
	if err != nil {
		return err
	}
	if !ok {
		return c.do(ctx, http.MethodPost, "repos/"+nwo+"/rulesets", Ruleset(), nil)
	}
	return c.do(ctx, http.MethodPut, fmt.Sprintf("repos/%s/rulesets/%d", nwo, id), Ruleset(), nil)
}

// Skipped names what setup leaves alone on a private repository. GitHub Free
// enforces neither rulesets nor secret scanning on private repositories, and
// the decision is made on the repository's visibility rather than on a plan
// name, which the API reports differently per account type. On a paid plan,
// drop the ruleset from this list.
var Skipped = []string{"ruleset", "secret scanning"}

func skipped(private bool, group string) bool {
	return private && slices.Contains(Skipped, group)
}

// Apply sends each group of settings on its own, so that one refused group
// does not take the others with it, and returns every failure.
func (c *Client) Apply(ctx context.Context, nwo string, private bool) error {
	var errs []error
	if !skipped(private, "ruleset") {
		errs = append(errs, c.applyRuleset(ctx, nwo))
	}
	if !skipped(private, "secret scanning") {
		// A request of its own: the endpoint applies a body atomically, and
		// a rejection here must not cost the merge settings below.
		errs = append(errs, c.do(ctx, http.MethodPatch, "repos/"+nwo, map[string]any{
			"security_and_analysis": map[string]any{
				"secret_scanning":                 map[string]string{"status": "enabled"},
				"secret_scanning_push_protection": map[string]string{"status": "enabled"},
			},
		}, nil))
	}
	errs = append(errs,
		c.do(ctx, http.MethodPatch, "repos/"+nwo, map[string]any{
			"allow_auto_merge":       true,
			"allow_update_branch":    true,
			"delete_branch_on_merge": true,
			"has_wiki":               false,
			"has_projects":           false,
		}, nil),
		c.do(ctx, http.MethodPut, "repos/"+nwo+"/vulnerability-alerts", nil, nil),
		c.do(ctx, http.MethodPut, "repos/"+nwo+"/automated-security-fixes", nil, nil),
	)
	return errors.Join(errs...)
}

// Report writes the settings as they stand. Dependabot alerts are absent:
// the repository endpoint reports security updates only.
func (c *Client) Report(ctx context.Context, w io.Writer, nwo string) error {
	r, err := c.Repo(ctx, nwo)
	if err != nil {
		return err
	}
	vis := "public"
	if r.Private {
		vis = "private"
	}
	st := func(s *status) string {
		if s == nil || s.Status == "" {
			return "n/a"
		}
		return s.Status
	}
	ss, pp, du := "n/a", "n/a", "n/a"
	if sa := r.SecurityAndAnalysis; sa != nil {
		ss, pp, du = st(sa.SecretScanning), st(sa.SecretScanningPushProtection), st(sa.DependabotSecurityUpdates)
	}
	fmt.Fprintf(w, "repository:  %s (%s)\n", r.FullName, vis)
	fmt.Fprintf(w, "  default branch:          %s\n", r.DefaultBranch)
	fmt.Fprintf(w, "  secret scanning:         %s\n", ss)
	fmt.Fprintf(w, "  push protection:         %s\n", pp)
	fmt.Fprintf(w, "  dependabot updates:      %s\n", du)
	fmt.Fprintf(w, "  allow_auto_merge:        %t\n", r.AllowAutoMerge)
	fmt.Fprintf(w, "  allow_update_branch:     %t\n", r.AllowUpdateBranch)
	fmt.Fprintf(w, "  delete_branch_on_merge:  %t\n", r.DeleteBranchOnMerge)
	fmt.Fprintf(w, "  has_wiki / has_projects: %t / %t\n", r.HasWiki, r.HasProjects)

	if err := c.reportRuleset(ctx, w, nwo, r.Private); err != nil {
		return err
	}
	if r.Private && len(Skipped) > 0 {
		fmt.Fprintf(w, "  skipped on private repositories: %s (GitHub Free does not enforce them there)\n", strings.Join(Skipped, ", "))
	}
	return nil
}

func (c *Client) reportRuleset(ctx context.Context, w io.Writer, nwo string, private bool) error {
	if skipped(private, "ruleset") {
		fmt.Fprintf(w, "  ruleset %q:          skipped (private)\n", RulesetName)
		return nil
	}
	rs, err := c.findRuleset(ctx, nwo)
	if err != nil {
		return err
	}
	if rs == nil {
		fmt.Fprintf(w, "  ruleset %q:          (none)\n", RulesetName)
		return nil
	}
	types := make([]string, len(rs.Rules))
	for i, rule := range rs.Rules {
		types[i] = rule.Type
	}
	fmt.Fprintf(w, "  ruleset %q:          %s, %d bypass actor(s)\n", rs.Name, rs.Enforcement, len(rs.BypassActors))
	fmt.Fprintf(w, "    rules:                 %s\n", strings.Join(types, ", "))
	return nil
}
