package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/chispero-labs/capataz/internal/task"
	"github.com/chispero-labs/capataz/internal/worker"
)

// screen drives the model without a terminal.
type screen struct {
	t *testing.T
	*model
}

func newScreen(t *testing.T, run func(context.Context, task.Request, func(any)) (*task.Result, error)) *screen {
	s := &screen{t, newModel(Options{Project: "app", Workers: []string{"claude", "kiro"}, Run: run})}
	s.Init()
	s.Update(tea.WindowSizeMsg{Width: 80, Height: 40})
	return s
}

func (s *screen) press(code rune, mod tea.KeyMod) tea.Cmd {
	_, cmd := s.Update(tea.KeyPressMsg{Code: code, Mod: mod})
	return cmd
}

func (s *screen) submit(text string) {
	for _, r := range text {
		s.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	s.press(tea.KeyEnter, 0)
}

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
		return &task.Result{Task: r.Task, Branch: fmt.Sprintf("capataz/%d", len(requests)), Summary: "main.go | 2 +-"}, nil
	})
	s.shows("The crew is ready", "app", "claude")
	s.press(tea.KeyTab, 0)
	s.submit("do it")
	s.finishTask()
	s.shows("› do it", "I will add main.go", "✓ write", "▸ test", "● $ go test", "… 14 more lines",
		"main.go  +1 -1", "- old", "+ new", "✓ Done", "git diff HEAD...capataz/1", "continues capataz/1")
	if got := ansi.Strip(s.View().Content); strings.Contains(got, "Terminal") || strings.Contains(got, "noise") {
		t.Errorf("the screen shows old or technical details:\n%s", got)
	}
	s.press('o', tea.ModCtrl)
	if got := s.view.GetContent(); strings.Contains(got, "more lines") {
		t.Error("ctrl+o does not show everything")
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
	if p := requests[1].Previous; p == nil || p.Branch != "capataz/1" {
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
		return &task.Result{Branch: "capataz/x"}, context.Cause(ctx)
	})
	s.submit("wait")
	s.press('c', tea.ModCtrl) // stops the task, not capataz
	s.shows("Stopping…", "saving what is done so far")
	s.finishTask()
	s.shows("Unfinished work saved", "✗ stopped by you")
	if !errors.Is(s.outcome.Err, errStopped) {
		t.Errorf("err = %v", s.outcome.Err)
	}
	if cmd := s.press('c', tea.ModCtrl); cmd == nil {
		t.Error("ctrl+c does not close capataz when idle")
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
