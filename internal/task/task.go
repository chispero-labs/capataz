// Package task gives a task to a worker and saves the result as a branch.
package task

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/chispero-labs/capataz/internal/crisol"
	"github.com/chispero-labs/capataz/internal/worker"
	"github.com/chispero-labs/capataz/internal/workspace"
)

// Request describes a task.
type Request struct {
	Dir     string // any folder in the project
	Worker  string
	Task    string
	Timeout time.Duration
	// Previous is the result that this task continues. Nil starts from the
	// user's last commit.
	Previous *Result
}

// Result is what a worker changed.
type Result struct {
	Task          string
	Branch        string // empty when nothing changed
	Summary, Diff string
}

// Besides the events of package worker, Run reports these.
type (
	// Phase says what capataz itself is doing.
	Phase string
	// Notice is something that the user should know.
	Notice string
)

// Run does the task. It returns a result, even together with an error, when
// there is work to keep. When ctx ends, it stops the worker and saves its work.
func Run(ctx context.Context, r Request, emit func(event any)) (*Result, error) {
	w, err := workspace.Open(r.Dir, r.Worker)
	if err != nil {
		return nil, err
	}
	defer w.Close()
	ctx, cancel := context.WithTimeoutCause(ctx, r.Timeout, fmt.Errorf("stopped after %s", r.Timeout))
	defer cancel()

	prompt, from := r.Task, ""
	if p := r.Previous; p != nil && p.Branch != "" {
		from = p.Branch
		prompt = fmt.Sprintf("The last commit in this repository is the result of an earlier task:\n\n%s\n\n"+
			"Continue from it with this new task:\n\n%s", p.Task, r.Task)
	} else if dirty, err := w.Dirty(); err != nil {
		return nil, err
	} else if dirty {
		emit(Notice("The worker starts from your last commit, without your uncommitted changes."))
	}

	emit(Phase("Preparing a copy of the project"))
	// Processes from the last task may still be running in the sandbox.
	if err := crisol.Stop(r.Worker, w.Folder); err != nil {
		return nil, err
	}
	if err := w.Fill(from); err != nil {
		return nil, err
	}
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}

	emit(Phase("Starting " + r.Worker))
	log, err := os.OpenFile(w.Log, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	defer log.Close()
	var last []string
	workErr := worker.Run(ctx, crisol.ACP(r.Worker, w.Folder), w.Folder, prompt, func(event any) {
		if line, ok := event.(worker.Log); ok {
			fmt.Fprintln(log, line)
			last = append(last[max(0, len(last)-9):], string(line))
		}
		emit(event)
	})
	switch {
	case errors.Is(workErr, worker.ErrSignIn):
		return nil, fmt.Errorf("%s is not signed in; run: crisol login %[1]s '%s'", r.Worker,
			strings.ReplaceAll(w.Folder, "'", `'\''`))
	case workErr != nil && ctx.Err() == nil && len(last) > 0:
		workErr = fmt.Errorf("%w\n\nLast messages (all in %s):\n  %s", workErr, w.Log, strings.Join(last, "\n  "))
	}

	// Save what there is, even if the worker did not finish.
	emit(Phase("Saving the result"))
	if err := crisol.Stop(r.Worker, w.Folder); err != nil {
		return nil, errors.Join(workErr, notSaved(w, err))
	}
	result := &Result{Task: r.Task, Branch: branchName(r.Task)}
	changes, err := w.Save(result.Branch, message(r.Task, r.Worker))
	if err != nil {
		return nil, errors.Join(workErr, notSaved(w, err))
	}
	if changes == nil {
		result.Branch = ""
	} else {
		result.Summary, result.Diff = worker.Clean(changes.Summary), worker.Clean(changes.Diff)
	}
	return result, workErr
}

func notSaved(w *workspace.Workspace, err error) error {
	return fmt.Errorf("the result is not saved, only in %s: %w", w.Folder, err)
}

// branchName is readable, and different every time.
func branchName(task string) string {
	var slug strings.Builder
	for _, r := range strings.ToLower(task) {
		if slug.Len() == 30 {
			break
		}
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			slug.WriteRune(r)
		} else if s := slug.String(); s != "" && !strings.HasSuffix(s, "-") {
			slug.WriteByte('-')
		}
	}
	id := make([]byte, 3)
	_, _ = rand.Read(id) // never fails
	return "capataz/" + strings.TrimPrefix(strings.Trim(slug.String(), "-")+"-"+hex.EncodeToString(id), "-")
}

func message(task, worker string) string {
	subject, _, more := strings.Cut(task, "\n")
	if r := []rune(subject); len(r) > 72 {
		subject, more = string(r[:69])+"...", true
	}
	if more {
		subject += "\n\n" + task
	}
	return subject + "\n\nCapataz-Worker: " + worker
}
