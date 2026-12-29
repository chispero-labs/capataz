package site

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// From Docker's documentation.
const table = `APPROVAL                                              SANDBOX      TITLE                 DETAIL                                                                              OPTIONS
network:cWtN-4xUrNjxh4ouezcstgjrky6Rg57QfeRe3WEkyyY   my-sandbox   api.example.com:443   Protocol: TCP Resource type: domain approval required by policy "default network"   allow (Allow), dismiss (Dismiss)
`

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	script := `#!/bin/sh
case "$2" in
ls) echo '[{"name":"crisol-kiro-x-app-1","agent":"kiro","status":"stopped","workspaces":["/x"]},
  {"name":"crisol-lumo-app-2","agent":"shell","status":"running","workspaces":["/a b","/c"]},
  {"name":"mine","agent":"shell","status":"running"}]' ;;
policy) cat "` + dir + `/table" ;;
esac
`
	for name, text := range map[string]string{"sbx": script, "table": table} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Site{Workers: []string{"kiro", "kiro-x", "lumo"}}.Load()
	if err != nil {
		t.Fatal(err)
	}
	want := State{
		Sandboxes: []Sandbox{
			{"crisol-lumo-app-2", "lumo", "running", "/a b", true},
			{"mine", "shell", "running", "", false},
			{"crisol-kiro-x-app-1", "kiro-x", "stopped", "/x", true},
		},
		Approvals: []Approval{{"network:cWtN-4xUrNjxh4ouezcstgjrky6Rg57QfeRe3WEkyyY", "my-sandbox", "api.example.com:443",
			`Protocol: TCP Resource type: domain approval required by policy "default network"`,
			[]Option{{"allow", "Allow"}, {"dismiss", "Dismiss"}}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	for _, none := range []string{"", "No pending approvals.\n"} {
		if a := parseApprovals(none); a != nil {
			t.Errorf("parseApprovals(%q) = %v", none, a)
		}
	}
}
