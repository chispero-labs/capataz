package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chispero-labs/chispa/internal/lead"
)

// connect starts chispa mcp as a lead would.
func connect(t *testing.T) (*mcp.ClientSession, *exec.Cmd) {
	t.Helper()
	cmd := exec.Command("chispa", "mcp")
	cmd.Stderr = os.Stderr
	session, err := mcp.NewClient(&mcp.Implementation{Name: "lead", Version: "1"}, nil).
		Connect(t.Context(), &mcp.CommandTransport{Command: cmd, TerminateDuration: 20 * time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session, cmd
}

// call uses a tool and reads its answer into out. It returns a tool's error.
func call(t *testing.T, s *mcp.ClientSession, tool string, in map[string]any, out any) string {
	t.Helper()
	r, err := s.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: in})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	text := r.Content[0].(*mcp.TextContent).Text
	if r.IsError {
		return text
	}
	if out != nil {
		must(json.Unmarshal([]byte(text), out))
	}
	return ""
}

func delegate(t *testing.T, s *mcp.ClientSession, in map[string]any) lead.Task {
	t.Helper()
	var started lead.Task
	if msg := call(t, s, "delegate", in, &started); msg != "" {
		t.Fatal(msg)
	}
	if started.State != lead.Working || started.ID == "" {
		t.Fatalf("started = %+v", started)
	}
	return started
}

func result(t *testing.T, s *mcp.ClientSession, id string) (r lead.Task) {
	t.Helper()
	if msg := call(t, s, "result", map[string]any{"task_id": id}, &r); msg != "" {
		t.Fatal(msg)
	}
	return r
}

func TestLeadDelegates(t *testing.T) {
	project, _ := setup(t)
	s, _ := connect(t)

	var workers struct {
		Workers []struct {
			Name     string
			SignedIn *bool `json:"signed_in"`
		}
		Problem string
	}
	if msg := call(t, s, "list_workers", nil, &workers); msg != "" {
		t.Fatal(msg)
	}
	if len(workers.Workers) != 2 || workers.Workers[0].Name != "claude" || workers.Workers[0].SignedIn != nil {
		t.Errorf("workers = %+v", workers)
	}
	check(t, "problem", workers.Problem, "sbx is not installed")

	first := result(t, s, delegate(t, s, map[string]any{"worker": "claude", "task": "write"}).ID)
	if first.State != lead.Done || first.Ended == nil || first.Error != "" {
		t.Errorf("result = %+v", first)
	}
	same(t, "file", runGit(project, "show", first.Branch+":new.txt"), "new")
	same(t, "review", first.Review, "git diff HEAD..."+first.Branch)
	same(t, "cost", first.Cost, "about $0.42 at API prices")
	same(t, "message", first.Message, "Hello [31mred")
	check(t, "summary", first.Summary, "new.txt")
	log, err := os.ReadFile(first.Log)
	must(err)
	check(t, "log", string(log), "> $ ls\n  a.txt\n")

	second := result(t, s, delegate(t, s, map[string]any{"worker": "claude", "task": "commit", "continue_from": first.ID}).ID)
	same(t, "parent", runGit(project, "rev-parse", second.Branch+"^"), runGit(project, "rev-parse", first.Branch))
	same(t, "user's state", runGit(project, "status", "--porcelain", "--branch"), "## main")

	failed := result(t, s, delegate(t, s, map[string]any{"worker": "claude", "task": "sign in"}).ID)
	if failed.State != lead.Failed {
		t.Errorf("state = %s", failed.State)
	}
	check(t, "error", failed.Error, "run: crisol login claude")

	// Another session finds the same tasks.
	other, _ := connect(t)
	var list struct{ Tasks []lead.Task }
	if msg := call(t, other, "status", nil, &list); msg != "" {
		t.Fatal(msg)
	}
	if len(list.Tasks) != 3 {
		t.Fatalf("tasks = %+v", list.Tasks)
	}
	same(t, "branch", result(t, other, first.ID).Branch, first.Branch)
}

func TestLeadUsesWorkerFiles(t *testing.T) {
	_, fake := setup(t)
	hire("tests", "---\ndescription: Writes tests\nworker: claude\nmodel: a\n---\nBe brief.\n")
	hire("broken", "nothing")
	s, _ := connect(t)
	var out struct {
		Workers []struct{ Name, Description, Agent, Model string }
		Problem string
	}
	if msg := call(t, s, "list_workers", nil, &out); msg != "" {
		t.Fatal(msg)
	}
	same(t, "workers", fmt.Sprint(out.Workers), "[{tests Writes tests claude a} {claude  claude } {kiro  kiro }]")
	check(t, "problem", out.Problem, "broken.md: the first line must be ---")

	r := result(t, s, delegate(t, s, map[string]any{"worker": "tests", "task": "write"}).ID)
	if r.State != lead.Done || r.Worker != "tests" || r.Agent != "claude" || r.Model != "Small" || r.Task != "write" {
		t.Errorf("result = %+v", r)
	}
	prompt, err := os.ReadFile(filepath.Join(fake, "prompt"))
	must(err)
	check(t, "prompt", string(prompt), "Be brief.")
}

func TestLeadMistakes(t *testing.T) {
	setup(t)
	s, _ := connect(t)
	nothing := result(t, s, delegate(t, s, map[string]any{"worker": "claude", "task": "nothing"}).ID)
	if nothing.State != lead.Done || nothing.Branch != "" {
		t.Errorf("result = %+v", nothing)
	}
	for _, tt := range []struct {
		tool string
		in   map[string]any
		want string
	}{
		{"delegate", map[string]any{"worker": "nope", "task": "x"}, `unknown worker "nope"; choose from claude, kiro`},
		{"delegate", map[string]any{"worker": "claude", "task": " "}, "the task is empty"},
		{"delegate", map[string]any{"worker": "claude", "task": "x", "timeout_minutes": 241}, "from 1 to 240"},
		{"delegate", map[string]any{"worker": "claude", "task": "x", "continue_from": nothing.ID}, "has no branch to continue from"},
		{"status", map[string]any{"task_id": "../../x"}, "there is no task"},
		{"result", map[string]any{"task_id": "20260101-000000-abcdef"}, "there is no task"},
		{"result", map[string]any{"task_id": nothing.ID, "wait_seconds": 9999}, "from 0 to 1500"},
		{"cancel", map[string]any{"task_id": "x"}, "there is no task"},
	} {
		check(t, tt.tool, call(t, s, tt.tool, tt.in, nil), tt.want)
	}
}

func TestLeadCancels(t *testing.T) {
	project, fake := setup(t)
	s, cmd := connect(t)
	started := delegate(t, s, map[string]any{"worker": "claude", "task": "hang"})
	waitForWorker(t, fake, cmd)

	// The state can be asked for while the worker works, and one task runs at a time.
	var now lead.Task
	if msg := call(t, s, "result", map[string]any{"task_id": started.ID, "wait_seconds": 0}, &now); msg != "" || now.State != lead.Working {
		t.Errorf("state = %s %s", now.State, msg)
	}
	check(t, "second task", call(t, s, "delegate", map[string]any{"worker": "kiro", "task": "write"}, nil), "claude is still working on task "+started.ID)
	other, _ := connect(t)
	check(t, "cancel elsewhere", call(t, other, "cancel", map[string]any{"task_id": started.ID}, nil), "started from another session")

	if msg := call(t, s, "cancel", map[string]any{"task_id": started.ID}, nil); msg != "" {
		t.Fatal(msg)
	}
	r := result(t, s, started.ID)
	if r.State != lead.Cancelled {
		t.Errorf("result = %+v", r)
	}
	same(t, "file", runGit(project, "show", r.Branch+":partial.txt"), "partial")
}

func TestLeadLeaves(t *testing.T) {
	for _, killed := range []bool{false, true} {
		project, fake := setup(t)
		s, cmd := connect(t)
		started := delegate(t, s, map[string]any{"worker": "claude", "task": "hang"})
		waitForWorker(t, fake, cmd)
		if killed {
			must(cmd.Process.Kill())
		}
		_ = s.Close() // waits for chispa, which saves the work first

		other, _ := connect(t)
		r := result(t, other, started.ID)
		if killed {
			if r.State != lead.Interrupted || r.Branch != "" {
				t.Errorf("after a kill: %+v", r)
			}
			continue
		}
		if r.State != lead.Cancelled {
			t.Errorf("after closing: %+v", r)
		}
		same(t, "file", runGit(project, "show", r.Branch+":partial.txt"), "partial")
	}
}

func TestSetupClaude(t *testing.T) {
	_, fake := setup(t)
	code, _, stderr := chispa("setup", "claude", "--yes")
	if code != 1 {
		t.Errorf("exit code = %d", code)
	}
	check(t, "stderr", stderr, "Claude Code is not installed")

	calls := filepath.Join(fake, "claude-calls")
	claude := filepath.Join(os.Getenv("PATH"), "claude")
	must(os.WriteFile(claude, []byte("#!/bin/sh\necho \"$*\" >> '"+calls+"'\necho Added\n"), 0o755))
	code, stdout, stderr := chispa("setup", "claude") // the tests have no terminal
	if code != 2 {
		t.Errorf("exit code = %d", code)
	}
	check(t, "stdout", stdout, "claude mcp add --scope user chispa -- '")
	check(t, "stderr", stderr, "add --yes")
	if _, err := os.Stat(calls); err == nil {
		t.Error("changed the settings without a yes")
	}

	code, stdout, _ = chispa("setup", "claude", "--yes")
	if code != 0 {
		t.Errorf("exit code = %d", code)
	}
	check(t, "stdout", stdout, "Added\n")
	got, err := os.ReadFile(calls)
	must(err)
	same(t, "call", strings.TrimSpace(string(got)), "mcp add --scope user chispa -- "+filepath.Join(os.Getenv("PATH"), "chispa")+" mcp")

	must(os.WriteFile(claude, []byte("#!/bin/sh\necho 'already exists' >&2\nexit 1\n"), 0o755))
	code, _, stderr = chispa("setup", "claude", "--yes")
	if code != 1 {
		t.Errorf("exit code = %d", code)
	}
	check(t, "stderr", stderr, "already exists")
	code, _, _ = chispa("setup", "vim")
	if code != 2 {
		t.Errorf("exit code = %d", code)
	}
}

func TestSetupOpenCode(t *testing.T) {
	_, fake := setup(t)
	calls := filepath.Join(fake, "calls")
	install := func(version string) {
		must(os.WriteFile(filepath.Join(os.Getenv("PATH"), "opencode"), []byte("#!/bin/sh\n"+
			"[ \"$1\" = --version ] && echo '"+version+"' && exit\necho \"$*\" >> '"+calls+"'\necho Added\n"), 0o755))
	}
	install("1.18.3")
	code, _, stderr := chispa("setup", "opencode", "--yes")
	if code != 1 {
		t.Errorf("exit code = %d", code)
	}
	check(t, "stderr", stderr, "this needs OpenCode 2, and you have 1.18.3")
	if _, err := os.Stat(calls); err == nil {
		t.Error("changed the settings of an old version")
	}

	install("opencode v2.7.0")
	code, stdout, stderr := chispa("setup", "opencode", "--yes")
	if code != 0 {
		t.Errorf("exit code = %d: %s", code, stderr)
	}
	check(t, "stdout", stdout, "It replaces a server named chispa")
	got, err := os.ReadFile(calls)
	must(err)
	same(t, "call", strings.TrimSpace(string(got)), "mcp add --global chispa -- "+filepath.Join(os.Getenv("PATH"), "chispa")+" mcp")
}
