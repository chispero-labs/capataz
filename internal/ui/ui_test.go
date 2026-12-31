package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/chispero-labs/chispa/internal/crisol"
	"github.com/chispero-labs/chispa/internal/site"
	"github.com/chispero-labs/chispa/internal/task"
	"github.com/chispero-labs/chispa/internal/worker"
)

// screen drives the model without a terminal.
type screen struct {
	t *testing.T
	*model
}

func newScreen(t *testing.T, run func(context.Context, task.Request, func(any)) (*task.Result, error)) *screen {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // not the worker files of who runs the tests
	s := &screen{t, newModel(Options{Version: "1.2.3", Dir: "/code/app", Project: "app", Workers: []string{"claude", "kiro"}, Run: run, Site: &fakeSite{},
		Installed: func() []string { return []string{"kiro", "opencode"} }})}
	s.Init()
	s.loading = false // its command does not run here
	s.Update(tea.WindowSizeMsg{Width: 80, Height: 44})
	return s
}

func (s *screen) press(code rune, mod tea.KeyMod) tea.Cmd {
	_, cmd := s.Update(tea.KeyPressMsg{Code: code, Mod: mod})
	return cmd
}

func (s *screen) typeText(text string) {
	for _, r := range text {
		s.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// submit types text and enter, and runs what follows, except tasks.
func (s *screen) submit(text string) {
	s.typeText(text)
	s.do(tea.KeyEnter)
}

func (s *screen) do(key rune) {
	if cmd := s.press(key, 0); cmd != nil && !s.running {
		s.Update(cmd())
	}
}

// wait lets the pause pass in which a new dialog ignores keys.
func (s *screen) wait() { s.dialog().quiet = time.Time{} }

func (s *screen) finishTask() {
	for s.running {
		s.Update(s.listen()())
	}
}

func (s *screen) shows(want ...string) {
	s.t.Helper()
	got := ansi.Strip(s.View().Content)
	for _, w := range want {
		if !strings.Contains(got, w) {
			s.t.Errorf("the screen does not show %q:\n%s", w, got)
		}
	}
	if h := strings.Count(got, "\n") + 1; h != s.height {
		s.t.Errorf("the screen has %d lines, want %d", h, s.height)
	}
	for l := range strings.Lines(got) {
		if w := ansi.StringWidth(strings.TrimRight(l, "\n")); w > s.width {
			s.t.Errorf("a line is %d wide: %q", w, l)
		}
	}
}

func TestConversation(t *testing.T) {
	var requests []task.Request
	s := newScreen(t, func(_ context.Context, r task.Request, emit func(any)) (*task.Result, error) {
		requests = append(requests, r)
		emit(task.Phase("Starting claude"))
		emit(worker.Log("noise"))
		emit(worker.Text{Text: "I will **add** "})
		emit(worker.Text{Text: "`main.go`"})
		emit(worker.Plan{{Text: "write", Done: true}, {Text: "test", Active: true}})
		emit(worker.Tool{ID: "1", Title: "Terminal"})
		emit(worker.Tool{ID: "1", Command: "go test", Output: strings.Repeat("ok\n", 20), Known: true, Done: true})
		emit(worker.Tool{ID: "2", Title: "Edit main.go", Done: true,
			Diffs: []worker.Diff{{Path: "main.go", Old: "a\nold\nb\n", New: "a\nnew\nb\n"}}})
		return &task.Result{Task: r.Task, Branch: fmt.Sprintf("chispa/%d", len(requests)), Summary: "main.go | 2 +-"}, nil
	})
	s.shows("I light the fire", "app", "claude")
	s.submit("/worker kiro")
	s.submit("do it")
	s.finishTask()
	s.shows("› do it", "I will add main.go", "✓ write", "▸ test", "● $ go test", "… 14 more lines",
		"main.go  +1 -1", "- old", "+ new", "✓ Done", "git diff HEAD...chispa/1", "continues chispa/1")
	if got := ansi.Strip(s.View().Content); strings.Contains(got, "Terminal") || strings.Contains(got, "noise") {
		t.Errorf("the screen shows old or technical details:\n%s", got)
	}
	s.submit("/details")
	if got := s.view.GetContent(); strings.Contains(got, "more lines") {
		t.Error("/details does not show everything")
	}

	s.submit("more")
	s.finishTask()
	s.submit("/new")
	s.submit("other")
	s.finishTask()
	if len(requests) != 3 {
		t.Fatalf("%d requests", len(requests))
	}
	if r := requests[0]; r.Worker != "kiro" || r.Task != "do it" || r.Previous != nil {
		t.Errorf("first request = %+v", r)
	}
	if p := requests[1].Previous; p == nil || p.Branch != "chispa/1" {
		t.Errorf("a follow-up continues from %+v", p)
	}
	if p := requests[2].Previous; p != nil {
		t.Errorf("after /new, the task continues from %+v", p)
	}
	if n := len(s.outcome.Results); n != 3 {
		t.Errorf("%d results", n)
	}
}

func TestStop(t *testing.T) {
	s := newScreen(t, func(ctx context.Context, _ task.Request, _ func(any)) (*task.Result, error) {
		<-ctx.Done()
		return &task.Result{Branch: "chispa/x"}, context.Cause(ctx)
	})
	s.submit("wait")
	s.press('c', tea.ModCtrl) // stops the task, not chispa
	s.shows("Stopping", "saving what is done so far")
	s.finishTask()
	s.shows("Unfinished work saved", "✗ stopped by you")
	if !errors.Is(s.outcome.Err, errStopped) {
		t.Errorf("err = %v", s.outcome.Err)
	}
	if cmd := s.press('c', tea.ModCtrl); cmd == nil {
		t.Error("ctrl+c does not close chispa when idle")
	}
}

type fakeSite struct {
	calls, signedIn []string
	keys            []crisol.Key
}

func (f *fakeSite) Load() (site.State, error) {
	return site.State{SignedIn: f.signedIn, Keys: f.keys,
		Approvals: []site.Approval{{ID: "n:1", Sandbox: "crisol-claude-app-1", Title: "go.dev:443", Detail: "why it asks", Here: true,
			Options: []site.Option{{ID: "allow", Label: "Allow"}, {ID: "dismiss", Label: "Dismiss"}}}},
		Sandboxes: []site.Sandbox{
			{Name: "crisol-claude-app-1", Agent: "claude", Status: "running", Folder: "/s/chispa/projects/1/claude/files/app", Crisol: true},
			{Name: "mine", Agent: "shell", Status: "stopped", Folder: "/x"}},
	}, nil
}
func (f *fakeSite) Stop(name string) error    { f.calls = append(f.calls, "stop "+name); return nil }
func (f *fakeSite) Remove(name string) error  { f.calls = append(f.calls, "rm "+name); return nil }
func (f *fakeSite) Answer(id, o string) error { f.calls = append(f.calls, id+" "+o); return nil }
func (f *fakeSite) Silence(c string, yes bool) error {
	f.calls = append(f.calls, fmt.Sprint("silence ", c, " ", yes))
	return nil
}
func (f *fakeSite) Login(a, folder string) (*exec.Cmd, func() error, error) {
	f.calls = append(f.calls, "login "+a)
	return exec.Command("true"), func() error { return nil }, nil
}

func (f *fakeSite) AddKey(k crisol.Key) *exec.Cmd {
	f.calls = append(f.calls, "add "+k.Provider+"/"+k.Name)
	return exec.Command("true")
}
func (f *fakeSite) RemoveKey(k crisol.Key) error {
	f.calls = append(f.calls, "remove "+k.Provider+"/"+k.Name)
	return nil
}
func (f *fakeSite) Usage() (string, error) {
	return "claude   Session   8% used\nkiro     credits   3 of 50 used", errors.New("mistral did not answer")
}

func TestModes(t *testing.T) {
	var modes []worker.Mode
	answer := ""
	s := newScreen(t, func(ctx context.Context, r task.Request, emit func(any)) (*task.Result, error) {
		modes = append(modes, r.Mode)
		if r.Mode == worker.Ask {
			answer = r.Ask(ctx, worker.Question{Tool: worker.Tool{Command: "rm x"}, Options: []worker.Option{{ID: "yes", Label: "Allow"}}})
		} else {
			emit(worker.Mode(worker.Skip)) // the worker does not have the mode
		}
		return nil, nil
	})
	s.submit("/mode")
	s.shows("❯ 1. default", "chosen now", "3. ask")
	s.do('2')
	s.shows("claude · auto mode · in a sandbox")
	s.submit("go")
	s.finishTask()
	s.shows("claude · skip mode · in a sandbox")
	s.submit("/mode nope")
	s.shows("I don't know the mode nope")
	s.submit("/mode ask")
	s.submit("go")
	for s.question == nil {
		s.Update(s.listen()())
	}
	s.shows("The worker wants to do this in its sandbox", "$ rm x", "Allow this in the sandbox?")
	s.wait()
	s.press(tea.KeyEnter, 0)
	s.finishTask()
	if got := fmt.Sprint(modes, answer); got != "[auto ask]yes" && got != "[auto ask] yes" {
		t.Errorf("modes and answer = %s", got)
	}
	s.request.NoSandbox = true
	s.submit("/mode skip")
	s.shows("Without a sandbox, workers always ask")
	if s.request.Mode != worker.Ask {
		t.Error("the mode changed without a sandbox")
	}
}

func TestKeys(t *testing.T) {
	s := newScreen(t, nil)
	fake := s.opts.Site.(*fakeSite)
	fake.keys = []crisol.Key{{Provider: "anthropic", Name: "default"}, {Provider: "mistral", Name: "home"}, {Provider: "mistral", Name: "work"}}
	s.submit("/keys")
	s.shows("❯ 1. anthropic/default", "2. mistral/home", "one of 2 keys", "4. Add a key…", "config.toml")
	s.do('3')
	s.shows("Delete the key mistral/work?", "❯ 1. No, keep it")
	s.do('2')
	s.shows("✓ Deleted the key mistral/work")
	s.do('4')
	s.shows("A key for which provider?", "/keys add anthropic <name>")
	s.press('1', 0) // would replace a key
	s.press('6', 0)
	if s.dialog() != nil {
		t.Error("the dialogs stay open")
	}
	s.typeText("/keys add mistral play")
	s.press(tea.KeyEnter, 0)
	s.submit("/keys add nobody")
	s.shows("The providers are anthropic,")
	if got := strings.Join(fake.calls, ", "); got != "remove mistral/work, add mistral/default, add mistral/play" {
		t.Errorf("calls = %s", got)
	}
}

func TestUsage(t *testing.T) {
	cost := 0.5
	s := newScreen(t, func(_ context.Context, _ task.Request, emit func(any)) (*task.Result, error) {
		emit(worker.Spend{Amount: cost / 2, Currency: "USD"})
		emit(worker.Spend{Amount: cost, Currency: "USD"}) // cumulative
		return nil, nil
	})
	for range 2 {
		s.submit("go")
		s.finishTask()
	}
	s.shows("0 steps, about $0.50 at API prices. No files changed.")
	s.submit("/usage")
	s.shows("claude     about $1.00 at API prices", "8% used", "3 of 50 used", "✗ mistral did not answer")
	cost = 0
	s.submit("go")
	s.finishTask()
	if s.spent["claude USD"].Amount != 1 {
		t.Errorf("spent = %v", s.spent)
	}
}

func TestCommandsKeepTheMascotBusy(t *testing.T) {
	s := newScreen(t, nil)
	s.typeText("/usage")
	usage := s.press(tea.KeyEnter, 0)
	if s.mood != working {
		t.Errorf("mood during /usage = %d", s.mood)
	}
	s.Update(s.act("Stopped x", func() error { return nil })())
	if s.mood != working {
		t.Error("the mascot rests while /usage still runs")
	}
	s.Update(usage()) // one provider fails
	if s.mood != upset {
		t.Errorf("mood after a failure = %d", s.mood)
	}
	s.Update(s.act("Stopped x", func() error { return nil })())
	if s.mood != happy || s.busy != 0 {
		t.Errorf("mood = %d, busy = %d", s.mood, s.busy)
	}
}

func TestConnectionsOfOtherProjects(t *testing.T) {
	s := newScreen(t, nil)
	s.Update(siteMsg{state: site.State{Approvals: []site.Approval{{ID: "1", Title: "here.example", Here: true}, {ID: "2", Title: "there.example"}}}})
	hidden := func(text string) {
		t.Helper()
		if strings.Contains(ansi.Strip(s.View().Content), text) {
			t.Errorf("the screen shows %q", text)
		}
	}
	s.connections()
	s.shows("in this project", "1. here.example", "2. Show all sandboxes…", "1 more connection")
	hidden("there.example")
	s.press('2', 0)
	s.shows("in all sandboxes", "here.example", "2. there.example", "3. Show only this project")
	s.press('3', 0)
	s.shows("in this project")
	hidden("there.example")
}

func TestSayingSomethingDoesNotBreakTheText(t *testing.T) {
	s := newScreen(t, nil)
	s.event(worker.Text{Text: "before"})
	s.refresh()
	s.say("between")
	s.event(worker.Text{Text: "after"})
	s.refresh()
	s.shows("before", "between", "after")
}

func TestCommandMenu(t *testing.T) {
	s := newScreen(t, nil)
	s.typeText("/")
	s.shows("❯ /connections", "/sandboxes", "/worker", "/quit")
	s.typeText("no")
	s.shows("❯ /nosandbox")
	s.do(tea.KeyEscape)
	s.typeText("/s")
	s.do(tea.KeyDown)
	s.do(tea.KeyTab)
	if got := s.input.Value(); got != "/stop" {
		t.Errorf("tab completed to %q", got)
	}
	s.do(tea.KeyEscape)
	s.submit("/nothing")
	s.shows("I don't know /nothing")
	s.submit("/worker kiro")
	if s.request.Worker != "kiro" {
		t.Error("/worker kiro did not choose kiro")
	}
	s.running = true
	s.submit("/new")
	s.shows("/new has to wait until the task ends")
}

func TestCommandSearch(t *testing.T) {
	for text, want := range map[string]string{
		"/quit": "/quit", "/exit": "/quit", "/ex": "/quit", "/EXIT": "/quit", "/q": "/quit", "/qiut": "/quit", "/exti": "/quit",
		"/agent": "/worker", "/clear": "/new", "/cancel": "/stop", "/verbose": "/details", "/yolo": "/nosandbox", "/sandbox": "/sandbox",
		"/sandboxs": "/sandboxes", "/conections": "/connections", "/signin": "/login", "/?": "/help", "/s": "/sandboxes", "/computer": "/nosandbox",
		"/xyzzy": "",
	} {
		got := ""
		if found := search(text); len(found) > 0 {
			got = found[0].name
		}
		if got != want {
			t.Errorf("%s finds %q first, want %q", text, got, want)
		}
	}
	seen := map[string]string{}
	for _, c := range commands() {
		for _, w := range append(strings.Fields(c.also), c.name[1:]) {
			if other := seen[w]; other != "" {
				t.Errorf("%q means both %s and %s", w, other, c.name)
			}
			seen[w] = c.name
		}
	}

	s := newScreen(t, nil)
	s.typeText("/exi")
	s.shows("❯ /quit", "(exit) close chispa")
	s.do(tea.KeyEscape)
	s.submit("/agent kiro")
	if s.request.Worker != "kiro" {
		t.Error("/agent kiro did not choose kiro")
	}
	s.submit("/wroker claude")
	s.shows("Did you mean /worker?")
	for _, text := range []string{"/exit", "exit", "Quit"} {
		s.typeText(text)
		if cmd := s.press(tea.KeyEnter, 0); cmd == nil || s.running {
			t.Errorf("%q does not close chispa", text)
		}
	}
}

func TestWorkers(t *testing.T) {
	s := newScreen(t, nil)
	fake := s.opts.Site.(*fakeSite)
	fake.signedIn = []string{"kiro"}
	state, _ := fake.Load()
	s.Update(siteMsg{state: state})
	s.shows("● kiro") // claude cannot start
	s.submit("/worker")
	s.shows("❯ 1. kiro", "signed in, chosen now", "2. Sign in to another…  claude")
	s.do(tea.KeyDown)
	s.press(tea.KeyEnter, 0)
	s.shows("Sign in to which worker?", "❯ 1. claude")
	s.press(tea.KeyEnter, 0)
	if len(fake.calls) != 1 || fake.calls[0] != "login claude" || s.dialog() != nil {
		t.Errorf("calls = %v, dialog = %v", fake.calls, s.dialog())
	}
	s.shows("● claude (not signed in: /login)")
	fake.signedIn = []string{"claude", "kiro"}
	state, _ = fake.Load()
	s.Update(siteMsg{state: state})
	s.shows("● claude  ○ kiro  │  app", "/ for commands")

	// The user's choice stays, even without a login.
	s.submit("/worker kiro")
	state.SignedIn = []string{"claude"}
	s.Update(siteMsg{state: state})
	s.shows("● kiro (not signed in: /login)")

	s.request.NoSandbox = true
	s.submit("/worker")
	s.shows("NO SANDBOX", "1. kiro", "installed", "2. opencode")
}

func TestWorkerFiles(t *testing.T) {
	var got task.Request
	s := newScreen(t, func(_ context.Context, r task.Request, emit func(any)) (*task.Result, error) {
		got = r
		if r.Task != "silent" {
			emit(worker.Model("small-2"))
		}
		emit(worker.Text{Text: "Hello"})
		return nil, nil
	})
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "chispa", "workers")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"docs.md":  "---\ndescription: Writes docs\nworker: claude\n---\n",
		"tests.md": "---\ndescription: Writes tests\nworker: kiro\nmodel: small\n---\nRun them.\n",
		"wrong.md": "no settings",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fake := s.opts.Site.(*fakeSite)
	fake.signedIn = []string{"kiro"}
	state, _ := fake.Load()
	s.Update(siteMsg{state: state})
	s.submit("/worker")
	s.shows("1. docs", "claude, not signed in, Writes docs", "2. tests", "kiro · small, Writes tests",
		"❯ 3. kiro", "signed in, chosen now", "4. Sign in to another…")
	if text := s.dialog().text; !strings.Contains(text, "wrong.md: the first line must be ---") {
		t.Errorf("text = %q", text)
	}
	s.do('2')
	s.shows("✓ tests (kiro) does the next task.", "● tests (kiro)", "tests (kiro) · small ·")
	s.submit("go")
	s.finishTask()
	if got.Worker != "kiro" || got.Model != "small" || got.Instructions != "Run them." {
		t.Errorf("request = %+v", got)
	}
	s.shows("tests (kiro) · small-2 ·") // what the agent took
	s.site.Models = nil
	s.submit("silent") // an agent that does not say its model
	s.finishTask()
	s.shows("tests (kiro) · in a sandbox")

	s.submit("/worker")
	s.shows("❯ 2. tests", "kiro · small, chosen now, Writes tests")
	s.do(tea.KeyEscape)
	// The same agent without the file has no model or instructions.
	s.submit("/worker kiro")
	s.submit("go")
	s.finishTask()
	if got.Worker != "kiro" || got.Model != "" || got.Instructions != "" {
		t.Errorf("request = %+v", got)
	}
	s.submit("/worker docs")
	s.shows("docs (claude) does the next task", "claude does not seem to be signed in", "● docs (claude) (not signed in: /login)")
	s.submit("/worker wrong")
	s.shows("wrong is not available")

	// Without a sandbox, only installed agents count, and claude is not.
	s.request.NoSandbox = true
	s.submit("/worker")
	s.shows("1. tests", "2. kiro", "3. opencode")
}

func TestLayout(t *testing.T) {
	s := newScreen(t, nil)
	s.event(worker.Model("Big 5, medium effort"))
	s.shows("chispa v1.2.3", "claude · Big 5, medium effort · in a sandbox", "/code/app")
	lines := strings.Split(ansi.Strip(s.View().Content), "\n")
	if top := strings.Join(lines[:mascotHeight], "\n"); !strings.Contains(top, "chispa") || !strings.Contains(top, "❝") {
		t.Errorf("the mascot is not at the top:\n%s", top)
	}
	if last := lines[len(lines)-1]; !strings.Contains(last, "● claude") || !strings.Contains(last, "app") {
		t.Errorf("the last line is not the status: %q", last)
	}
}

func TestSections(t *testing.T) {
	s := newScreen(t, nil)
	s.submit("/connections")
	s.shows("Blocked connections", "❯ 1. go.dev:443  asked by crisol-claude-app-1")
	s.do(tea.KeyEnter)
	s.shows("Allow a connection to go.dev:443?", "why it asks", "❯ 1. Allow", "2. Dismiss", "3. Do not ask again", "4. Decide later")
	s.do(tea.KeyEnter)
	s.shows("✓ Allow: go.dev:443")
	s.do(tea.KeyEscape)

	s.submit("/sandboxes")
	s.shows("claude     ● running", "app (worker's copy)", "shell      ○ stopped")
	s.do(tea.KeyEnter)
	s.shows("Stop ", "Sign in", "Delete…")
	s.do('1')
	s.do(tea.KeyDown)
	s.do(tea.KeyEnter)
	s.do('1') // delete
	s.shows("Delete mine?", "❯ 1. No, keep it")
	s.do(tea.KeyEnter)
	s.do('1')
	s.do('2')
	want := "n:1 allow, stop crisol-claude-app-1, rm mine"
	if got := strings.Join(s.opts.Site.(*fakeSite).calls, ", "); got != want {
		t.Errorf("calls = %s, want %s", got, want)
	}

	// The sandbox of a running task is protected.
	s.running, s.folder = true, "/s/chispa/projects/1/claude/files/app"
	s.do(tea.KeyUp)
	s.do(tea.KeyEnter)
	s.shows("A worker is using it now", "❯ 1. Back")
}

func TestBlockedConnectionAsks(t *testing.T) {
	s := newScreen(t, nil)
	state, _ := s.opts.Site.Load()
	s.running, s.folder = true, "/s/chispa/projects/1/claude/files/app"
	s.typeText("I am typing")
	s.Update(siteMsg{state: state})
	if s.dialog() != nil {
		t.Fatal("a dialog opened while the user was typing")
	}
	s.shows("! 1 connection blocked: type /connections")
	other := state
	other.Approvals = append([]site.Approval{{ID: "n:2", Sandbox: "mine", Title: "example.com:443"}}, state.Approvals...)
	s.Update(siteMsg{state: other})
	s.shows("! 1 connection blocked: type /connections") // not those of other projects
	s.input.Reset()
	s.Update(siteMsg{state: state})
	s.shows("Allow a connection to go.dev:443?")
	s.press(tea.KeyEnter, 0) // too soon
	if s.dialog() == nil {
		t.Fatal("answered by accident")
	}
	s.wait()
	s.press('4', 0) // later
	s.Update(siteMsg{state: state})
	if s.dialog() != nil {
		t.Error("asked twice")
	}
}

func TestQuietConnections(t *testing.T) {
	s := newScreen(t, nil)
	state, _ := s.opts.Site.Load()
	s.running, s.folder = true, "/s/chispa/projects/1/claude/files/app"
	for quiet, hint := range map[site.Quiet]string{site.Telemetry: "telemetry, blocked by default", site.Silenced: "you chose not to be asked"} {
		state.Approvals[0].Quiet = quiet
		s.Update(siteMsg{state: state})
		if s.dialog() != nil || strings.Contains(ansi.Strip(s.View().Content), "blocked:") {
			t.Errorf("chispa asks about a quiet connection (%d)", quiet)
		}
		s.connections()
		s.shows(hint)
		s.do(tea.KeyEscape)
	}
	state.Approvals[0].Quiet = site.Silenced
	s.Update(siteMsg{state: state})
	s.connections()
	s.do(tea.KeyEnter)
	s.shows("1. Allow", "3. Ask me again")
	s.dialogs, s.running = nil, false

	state.Approvals[0].Quiet = site.Ask
	s.Update(siteMsg{state: state})
	s.connections()
	s.do(tea.KeyEnter)
	s.do('3')
	s.shows("chispa will not ask again: go.dev:443")
	if got := fmt.Sprint(s.opts.Site.(*fakeSite).calls); got != "[silence go.dev:443 true]" {
		t.Errorf("calls = %s", got)
	}
}

func TestListsKeepTheSelection(t *testing.T) {
	s := newScreen(t, nil)
	approval := func(id string) site.Approval { return site.Approval{ID: id, Title: id, Here: true} }
	load := func(a ...site.Approval) { s.Update(siteMsg{state: site.State{Approvals: a}}) }
	load(approval("good"))
	s.press(0, 0)
	s.connections()
	load(approval("evil"), approval("good"))
	if d := s.dialog(); d.choices[d.row].id != "good" {
		t.Error("the selection moved to another connection")
	}
	load(approval("evil"))
	s.press(tea.KeyEnter, 0)
	if len(s.dialogs) != 1 {
		t.Error("a key acted on a row that had just appeared")
	}
}

func TestNoSandbox(t *testing.T) {
	var answers []string
	s := newScreen(t, func(ctx context.Context, r task.Request, emit func(any)) (*task.Result, error) {
		if !r.NoSandbox {
			return nil, errors.New("in a sandbox")
		}
		answers = append(answers, r.Ask(ctx, worker.Question{
			Tool:    worker.Tool{Command: "echo " + strings.Repeat("x", 100) + "; rm -rf ~"},
			Options: []worker.Option{{ID: "yes", Label: "Allow"}, {ID: "no", Label: "Reject"}}}))
		return nil, nil
	})
	s.submit("/nosandbox")
	s.shows("use your logins", "❯ 1. No, keep the sandbox")
	s.wait()
	s.do(tea.KeyEnter)
	if s.request.NoSandbox {
		t.Fatal("the first choice accepts the risks")
	}
	s.submit("/nosandbox")
	s.wait()
	s.do('2')
	s.shows("NO SANDBOX")
	for _, how := range []string{"allow", "refuse", "stop"} {
		s.submit("go")
		for s.question == nil {
			s.Update(s.listen()())
		}
		s.shows("the worker wants to do this", "; rm -rf ~", "❯ 1. Allow", "2. Reject")
		s.press(tea.KeyEnter, 0) // too soon: perhaps the user was typing
		if s.question == nil {
			t.Fatal("answered by accident")
		}
		s.wait()
		switch how {
		case "allow":
			s.press(tea.KeyEnter, 0)
		case "refuse":
			s.press(tea.KeyEscape, 0)
		case "stop":
			s.press('c', tea.ModCtrl)
		}
		s.finishTask()
	}
	if got := strings.Join(answers, ","); got != "yes,," {
		t.Errorf("answers = %q", got)
	}
}

func TestMascotKeepsItsSize(t *testing.T) {
	if len(drawings) != len(pace) {
		t.Errorf("%d moods have drawings, want %d", len(drawings), len(pace))
	}
	for m, frames := range drawings {
		for i, rows := range frames {
			if len(rows) != 2*mascotHeight {
				t.Fatalf("mood %d, drawing %d has %d rows", m, i, len(rows))
			}
			for _, row := range rows {
				if len(row) != mascotWidth {
					t.Fatalf("mood %d, drawing %d: %q is %d wide", m, i, row, len(row))
				}
				for _, p := range []byte(row) {
					if p != '.' && pixels[p] == "" {
						t.Errorf("mood %d, drawing %d: no colour for %q", m, i, p)
					}
				}
			}
		}
		for i := range len(frames) * pace[m] {
			lines := strings.Split(ansi.Strip(drawMascot(m, i)), "\n")
			if len(lines) != mascotHeight {
				t.Errorf("mood %d, frame %d has %d lines", m, i, len(lines))
			}
			for _, l := range lines {
				if w := ansi.StringWidth(l); w != mascotWidth {
					t.Errorf("mood %d, frame %d: %q is %d wide", m, i, l, w)
				}
			}
		}
		if len(sayings[m]) == 0 {
			t.Errorf("mood %d has nothing to say", m)
		}
	}
}

func TestWaitingEyes(t *testing.T) {
	drawn := map[int]int{}
	for i := range 60 {
		drawn[waiting(i)]++
	}
	for d := range drawn {
		if d >= len(drawings[idle]) {
			t.Errorf("there is no drawing %d", d)
		}
	}
	if open := drawn[0] + drawn[1]; open < 45 || drawn[2] == 0 || drawn[4]+drawn[5] == 0 {
		t.Errorf("drawings shown: %v", drawn)
	}
}

func TestDemo(t *testing.T) {
	s := newScreen(t, nil)
	s.Update(tickMsg{})
	s.submit("/demo")
	shown := map[string]bool{}
	for range 200 {
		for _, d := range demo {
			if strings.Contains(ansi.Strip(s.top()), ": "+d.name) {
				shown[d.name] = true
			}
		}
		s.Update(tickMsg{})
	}
	if len(shown) != len(drawings) {
		t.Errorf("the demo showed %v", shown)
	}
	if strings.Contains(ansi.Strip(s.top()), "demo") {
		t.Error("the demo does not end")
	}
}

func TestFewColours(t *testing.T) {
	s := newScreen(t, nil)
	s.Update(tea.ColorProfileMsg{Profile: colorprofile.ANSI})
	if s.roomy() {
		t.Error("the mascot is drawn without the colours for its face")
	}
	s.Update(tea.ColorProfileMsg{Profile: colorprofile.ANSI256})
	if !s.roomy() {
		t.Error("the mascot is missing with 256 colours")
	}
}

func TestSmallWindow(t *testing.T) {
	s := newScreen(t, func(_ context.Context, _ task.Request, emit func(any)) (*task.Result, error) {
		emit(worker.Tool{ID: "1", Command: strings.Repeat("long ", 40), Output: "\t" + strings.Repeat("日本", 60), Done: true})
		return nil, errors.New(strings.Repeat("a long error ", 20))
	})
	s.submit("x")
	s.finishTask()
	s.Update(tea.WindowSizeMsg{Width: 40, Height: 14})
	s.shows("a long error")
}

func TestDiffLines(t *testing.T) {
	tests := []struct{ name, old, new, want string }{
		{"new file", "", "a\nb\n", "+a +b"},
		{"deleted text", "a\n", "", "-a"},
		{"same", "a\nb", "a\nb", ""},
		{"change", "1\n2\n3\n4\n5\n6\n7\n8\n9\n", "1\n2\n3\n4\nx\n6\n7\n8\n9\n", " 3  4 -5 +x  6  7"},
		{"two changes", "a\n1\n2\n3\n4\n5\n6\nb\n", "A\n1\n2\n3\n4\n5\n6\nB\n", "-a +A  1  2 @  5  6 -b +B"},
	}
	for _, tt := range tests {
		var got []string
		for _, l := range diffLines(tt.old, tt.new) {
			got = append(got, string(l.op)+l.text)
		}
		if s := strings.Join(got, " "); s != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, s, tt.want)
		}
	}
}
