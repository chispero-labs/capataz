package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chispero-labs/chispa/internal/lead"
)

// branchWith makes a result by hand: a branch from the last commit with one
// more file.
func branchWith(project, branch, file, text string) {
	runGit(project, "switch", "-qc", branch)
	path := filepath.Join(project, file)
	must(os.MkdirAll(filepath.Dir(path), 0o755))
	must(os.WriteFile(path, []byte(text), 0o644))
	runGit(project, "add", "-f", file)
	runGit(project, "commit", "-qm", "work")
	runGit(project, "switch", "-q", "main")
}

func TestApply(t *testing.T) {
	project, _ := setup(t)
	s, _ := connect(t)
	first := result(t, s, delegate(t, s, map[string]any{"worker": "claude", "task": "write"}).ID)
	second := result(t, s, delegate(t, s, map[string]any{"worker": "claude", "task": "commit", "continue_from": first.ID}).ID)
	must(os.WriteFile(filepath.Join(project, "notes.txt"), nil, 0o644)) // untracked files may stay
	must(os.Mkdir("sub", 0o755))
	t.Chdir("sub")

	head := runGit(project, "rev-parse", "HEAD")
	code, stdout, stderr := chispa("apply", first.ID)
	if code != 0 {
		t.Fatalf("exit code %d: %s", code, stderr)
	}
	check(t, "stdout", stdout, "new.txt")
	check(t, "stdout", stdout, "git merge --abort")
	same(t, "status", runGit(project, "status", "--porcelain"), "A  new.txt\n?? notes.txt")
	same(t, "HEAD", runGit(project, "rev-parse", "HEAD"), head)

	// The advice in the output works, and a follow-up's branch applies afterwards.
	runGit(project, "merge", "--abort")
	same(t, "status", runGit(project, "status", "--porcelain"), "?? notes.txt")
	for _, name := range []string{first.Branch, strings.TrimPrefix(second.Branch, "chispa/")} {
		if code, _, stderr := chispa("apply", name); code != 0 {
			t.Fatalf("exit code %d: %s", code, stderr)
		}
		runGit(project, "commit", "-q", "--no-edit")
	}
	same(t, "difference", runGit(project, "diff", "HEAD", second.Branch), "")
	_, _, stderr = chispa("apply", first.ID)
	check(t, "stderr", stderr, "already contains "+first.Branch)
}

func TestApplyKeepsTheUsersFiles(t *testing.T) {
	tests := []struct {
		name, file string
		prepare    func(project string)
		stderr     string
	}{
		{"uncommitted changes", "b.txt", func(p string) {
			must(os.WriteFile(filepath.Join(p, "a.txt"), []byte("mine\n"), 0o644))
		}, "you have uncommitted changes"},
		{"conflict", "a.txt", func(p string) {
			must(os.WriteFile(filepath.Join(p, "a.txt"), []byte("mine\n"), 0o644))
			runGit(p, "commit", "-qam", "mine")
		}, "conflict with chispa/x:\n  a.txt\n"},
		{"untracked file", "b.txt", func(p string) {
			must(os.WriteFile(filepath.Join(p, "b.txt"), []byte("mine\n"), 0o644))
		}, `move them first:` + "\n" + `  "b.txt"`},
		{"ignored file", "b.log", func(p string) {
			must(os.WriteFile(filepath.Join(p, "b.log"), []byte("mine\n"), 0o644))
		}, `move them first:` + "\n" + `  "b.log"`},
		{"ignored file instead of a folder", "b.log/c", func(p string) {
			must(os.WriteFile(filepath.Join(p, "b.log"), []byte("mine\n"), 0o644))
		}, `move them first:` + "\n" + `  "b.log/c"`},
		{"same changes", "b.txt", func(p string) {
			must(os.WriteFile(filepath.Join(p, "b.txt"), []byte("theirs\n"), 0o644))
			runGit(p, "add", "-A")
			runGit(p, "commit", "-qm", "same")
		}, "already have the changes"},
		{"another merge", "b.txt", func(p string) {
			runGit(p, "commit", "-q", "--allow-empty", "-m", "ours")
			runGit(p, "switch", "-qc", "other", "HEAD~1")
			runGit(p, "commit", "-q", "--allow-empty", "-m", "other")
			runGit(p, "switch", "-q", "main")
			runGit(p, "merge", "-q", "--no-commit", "other")
		}, "You have not concluded your merge"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			project, _ := setup(t)
			branchWith(project, "chispa/x", tt.file, "theirs\n")
			tt.prepare(project)
			state := func() string {
				files := ""
				for _, name := range []string{"a.txt", "b.txt", "b.log", ".git/MERGE_HEAD"} {
					b, _ := os.ReadFile(filepath.Join(project, name))
					files += name + ": " + string(b) + "\n"
				}
				return files + runGit(project, "status", "--porcelain", "--ignored")
			}
			before := state()
			code, stdout, stderr := chispa("apply", "x")
			if code != 1 || stdout != "" {
				t.Errorf("exit code %d, stdout %q", code, stdout)
			}
			check(t, "stderr", stderr, tt.stderr)
			same(t, "state", state(), before)
		})
	}
}

func TestApplyRunsNoHooks(t *testing.T) {
	project, fake := setup(t)
	runGit(project, "config", "core.hooksPath", "hooks")
	runGit(project, "switch", "-qc", "chispa/x")
	must(os.Mkdir("hooks", 0o755))
	for _, hook := range []string{"post-merge", "pre-merge-commit", "post-checkout", "post-index-change", "reference-transaction"} {
		must(os.WriteFile(filepath.Join("hooks", hook), []byte("#!/bin/sh\ntouch '"+filepath.Join(fake, "pwned")+"'\n"), 0o755))
	}
	runGit(project, "-c", "core.hooksPath=/dev/null", "add", "-A")
	runGit(project, "-c", "core.hooksPath=/dev/null", "commit", "-qm", "work")
	runGit(project, "-c", "core.hooksPath=/dev/null", "switch", "-q", "main")
	// Undoing a conflict happens while the worker's hooks are there.
	runGit(project, "branch", "chispa/conflict", "chispa/x")
	runGit(project, "-c", "core.hooksPath=/dev/null", "switch", "-q", "chispa/conflict")
	must(os.WriteFile("a.txt", []byte("theirs\n"), 0o644))
	runGit(project, "-c", "core.hooksPath=/dev/null", "commit", "-qam", "theirs")
	runGit(project, "-c", "core.hooksPath=/dev/null", "switch", "-q", "main")
	must(os.WriteFile("a.txt", []byte("mine\n"), 0o644))
	runGit(project, "commit", "-qam", "mine")
	_, _, stderr := chispa("apply", "conflict")
	check(t, "stderr", stderr, "conflict with chispa/conflict")
	if code, _, stderr := chispa("apply", "x"); code != 0 {
		t.Fatalf("exit code %d: %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join("hooks", "post-merge")); err != nil {
		t.Error("the changes are missing")
	}
	if _, err := os.Stat(filepath.Join(fake, "pwned")); err == nil {
		t.Error("a hook from the worker ran")
	}
}

func TestDiscard(t *testing.T) {
	project, _ := setup(t)
	s, _ := connect(t)
	r := result(t, s, delegate(t, s, map[string]any{"worker": "claude", "task": "write"}).ID)
	commit := runGit(project, "rev-parse", r.Branch)
	code, stdout, stderr := chispa("discard", r.ID)
	if code != 0 {
		t.Fatalf("exit code %d: %s", code, stderr)
	}
	check(t, "stdout", stdout, "To get it back: git branch "+r.Branch+" "+commit+"\n")
	same(t, "branches", runGit(project, "branch", "--list", "chispa/*"), "")
	for _, command := range []string{"apply", "discard"} {
		code, _, stderr = chispa(command, r.ID)
		if code != 1 {
			t.Errorf("exit code = %d", code)
		}
		check(t, "stderr", stderr, `there is no branch "`+r.Branch+`"`)
	}
}

func TestResultMistakes(t *testing.T) {
	project, fake := setup(t)
	branchWith(project, "chispa/x", "b.txt", "one\n")
	s, cmd := connect(t)
	nothing := result(t, s, delegate(t, s, map[string]any{"worker": "claude", "task": "nothing"}).ID)
	working := delegate(t, s, map[string]any{"worker": "claude", "task": "hang"})
	waitForWorker(t, fake, cmd)
	branches := runGit(project, "branch", "--list")
	for _, command := range []string{"apply", "discard"} {
		for _, tt := range []struct {
			args   []string
			code   int
			stderr string
		}{
			{nil, 2, "usage: chispa " + command},
			{[]string{"x", "y"}, 2, "usage: chispa " + command},
			{[]string{"--help"}, 2, "usage: chispa " + command},
			{[]string{"main"}, 1, `there is no branch "chispa/main"`},
			{[]string{"x~0"}, 1, `there is no branch "chispa/x~0"`},
			{[]string{"../main"}, 1, "there is no branch"},
			{[]string{"20260101-000000-abcdef"}, 1, "there is no task"},
			{[]string{nothing.ID}, 1, "has no branch, because nothing changed"},
			{[]string{working.ID}, 1, "claude is still working"},
		} {
			code, _, stderr := chispa(append([]string{command}, tt.args...)...)
			if code != tt.code {
				t.Errorf("%s %v: exit code = %d, want %d", command, tt.args, code, tt.code)
			}
			check(t, "stderr", stderr, tt.stderr)
		}
	}
	same(t, "branches", runGit(project, "branch", "--list"), branches)
	if msg := call(t, s, "cancel", map[string]any{"task_id": working.ID}, nil); msg != "" {
		t.Fatal(msg)
	}
	if r := result(t, s, working.ID); r.State != lead.Cancelled {
		t.Errorf("state = %s", r.State)
	}
}
