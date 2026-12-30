package site

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/chispero-labs/chispa/internal/crisol"
	"github.com/chispero-labs/chispa/internal/workspace"
)

// From Docker's documentation.
const table = `APPROVAL                                              SANDBOX             TITLE                 DETAIL                                                                              OPTIONS
network:cWtN-4xUrNjxh4ouezcstgjrky6Rg57QfeRe3WEkyyY   my-sandbox          api.example.com:443   Protocol: TCP Resource type: domain approval required by policy "default network"   allow (Allow), dismiss (Dismiss)
`

// lookups is the table with three more rows. Only the first is allowed without
// asking.
func lookups() string {
	header, _, _ := strings.Cut(table, "\n")
	at := strings.Index(header, "DETAIL")
	sandbox, title, options := strings.Index(header, "SANDBOX"), strings.Index(header, "TITLE"), strings.Index(header, "OPTIONS")
	var out strings.Builder
	for line := range strings.Lines(table) {
		out.WriteString(line[:at] + strings.Repeat(" ", 30) + line[at:]) // room for a longer title
	}
	for _, r := range [][3]string{
		{"network:2", "crisol-lumo-app-2", harmless},
		{"network:3", "crisol-lumo-app-2", "x" + harmless},
		{"network:4", "mine", harmless},
		{"network:5", "crisol-lumo-app-2", telemetry[0]},
		{"network:6", "crisol-kiro-app-4", "k.example:443"},
	} {
		fmt.Fprintf(&out, "%-*s%-*s%-*s%-*s%s\n", sandbox, r[0], title-sandbox, r[1], at+30-title, r[2],
			options-at, "Protocol: TCP", "allow (Allow)")
	}
	return out.String()
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "app")
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	t.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	root, err := filepath.EvalSymlinks(repo) // as Git names it
	if err != nil {
		t.Fatal(err)
	}
	folder := map[string]string{}
	for _, name := range []string{"kiro", "lumo", "mistral"} {
		w, err := workspace.Find(repo, name)
		if err == nil {
			err = w.SetSignedIn(name != "lumo")
		}
		if err == nil && name == "kiro" {
			err = w.SetModel("Big 5")
		}
		if err != nil {
			t.Fatal(err)
		}
		folder[name] = w.Folder
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	script := `#!/bin/sh
case "$2" in
ls) echo '[{"name":"crisol-kiro-x-app-1","agent":"kiro","status":"stopped","workspaces":["/x"]},
  {"name":"crisol-lumo-app-2","agent":"shell","status":"running","workspaces":["/a b","/c"]},
  {"name":"crisol-lumo-app-3","agent":"shell","status":"stopped","workspaces":["` + folder["lumo"] + `"]},
  {"name":"crisol-kiro-app-4","agent":"kiro","status":"stopped","workspaces":["` + folder["kiro"] + `"]},
  {"name":"mine","agent":"shell","status":"running","workspaces":["` + root + `"]}]' ;;
secret) echo '{"secrets":[{"scope":"global","name":"anthropic"},{"scope":"elsewhere","name":"copilot"}]}' ;;
policy) if [ "$4" = respond ]; then echo "$5 $7" >> "` + dir + `/answers"; else cat "` + dir + `/table"; fi ;;
esac
`
	crisolScript := "#!/bin/sh\n[ \"$1 $2\" = 'key ls' ] && printf 'groq       default\\nlumo       personal, work\\n'\n"
	for name, text := range map[string]string{"sbx": script, "crisol": crisolScript, "table": lookups()} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	s := Site{Workers: []string{"claude", "copilot", "kiro", "kiro-x", "lumo", "mistral", "opencode"}, Dir: repo}
	for _, c := range []struct {
		title string
		yes   bool
	}{{"api.example.com:443", true}, {"x" + harmless, true}, {"x" + harmless, false}} {
		if err := s.Silence(c.title, c.yes); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	want := State{
		Sandboxes: []Sandbox{
			{"crisol-lumo-app-2", "lumo", "running", "/a b", true},
			{"mine", "shell", "running", root, false},
			{"crisol-kiro-x-app-1", "kiro-x", "stopped", "/x", true},
			{"crisol-lumo-app-3", "lumo", "stopped", folder["lumo"], true},
			{"crisol-kiro-app-4", "kiro", "stopped", folder["kiro"], true},
		},
		Approvals: []Approval{{"network:4", "mine", harmless, "Protocol: TCP", []Option{{"allow", "Allow"}}, Ask, true},
			{"network:6", "crisol-kiro-app-4", "k.example:443", "Protocol: TCP", []Option{{"allow", "Allow"}}, Ask, true},
			{"network:cWtN-4xUrNjxh4ouezcstgjrky6Rg57QfeRe3WEkyyY", "my-sandbox", "api.example.com:443",
				`Protocol: TCP Resource type: domain approval required by policy "default network"`,
				[]Option{{"allow", "Allow"}, {"dismiss", "Dismiss"}}, Silenced, false},
			{"network:3", "crisol-lumo-app-2", "x" + harmless, "Protocol: TCP", []Option{{"allow", "Allow"}}, Ask, false},
			{"network:5", "crisol-lumo-app-2", telemetry[0], "Protocol: TCP", []Option{{"allow", "Allow"}}, Telemetry, false}},
		// claude's login is on the host, kiro's in its sandbox, and lumo and
		// opencode have API keys. mistral's sandbox is gone, and copilot's login
		// belongs to another sandbox.
		SignedIn: []string{"claude", "kiro", "lumo", "opencode"},
		Keys:     []crisol.Key{{Provider: "groq", Name: "default"}, {Provider: "lumo", Name: "personal"}, {Provider: "lumo", Name: "work"}},
		Models:   map[string]string{"kiro": "Big 5"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "answers")); string(b) != "network:2 allow\n" {
		t.Errorf("answered %q", b)
	}
	for _, none := range []string{"", "No pending approvals.\n"} {
		if a := parseApprovals(none); a != nil {
			t.Errorf("parseApprovals(%q) = %v", none, a)
		}
	}
}
