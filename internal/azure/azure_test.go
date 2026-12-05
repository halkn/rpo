package azure

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/halkn/rpo/internal/testutil"
)

const stub = `case "$*" in
  "devops project list --state-filter wellFormed --detect false --output json")
    echo '{"continuationToken":"t1","value":[{"name":"p1"}]}' ;;
  "devops project list --state-filter wellFormed --continuation-token t1 --detect false --output json")
    echo '{"continuationToken":null,"value":[{"name":"p2"}]}' ;;
  "repos list --project p1 --detect false --output json")
    echo '[{"name":"a","remoteUrl":"https://org@dev.azure.com/org/p1/_git/a","project":{"name":"p1"}}]' ;;
  "repos list --project p2 --detect false --output json")
    echo '[{"name":"b","remoteUrl":"https://org@dev.azure.com/org/p2/_git/b","project":{"name":"p2"}},{"name":"off","isDisabled":true,"remoteUrl":"x"}]' ;;
  *) echo "unexpected: $*" >&2; exit 2 ;;
esac`

func TestListEveryProjectAndPage(t *testing.T) {
	testutil.Stub(t, map[string]string{"az": stub})
	repos, err := List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var urls []string
	for _, r := range repos {
		urls = append(urls, r.RemoteURL)
	}
	slices.Sort(urls)
	want := []string{"https://org@dev.azure.com/org/p1/_git/a", "https://org@dev.azure.com/org/p2/_git/b"}
	if !slices.Equal(urls, want) {
		t.Errorf("urls = %q", urls)
	}
}

func TestListNamesTheFailingProject(t *testing.T) {
	failing := strings.Replace(stub, `"repos list --project p2 --detect false --output json")`,
		`"repos list --project p2 --detect false --output json") echo "ERROR: boom" >&2; exit 1 ;;
  "never")`, 1)
	testutil.Stub(t, map[string]string{"az": failing})
	_, err := List(context.Background())
	if err == nil || !strings.Contains(err.Error(), "--project p2") || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v", err)
	}
}

func TestListNamesTheMissingExtension(t *testing.T) {
	testutil.Stub(t, map[string]string{"az": `echo "ERROR: 'devops' is misspelled" >&2; exit 2`})
	_, err := List(context.Background())
	if err == nil || !strings.Contains(err.Error(), "az extension add --name azure-devops") {
		t.Errorf("err = %v", err)
	}
}
