// Package task gives a task to a worker and saves the result as a branch.
package task

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/chispero-labs/chispa/internal/crisol"
	"github.com/chispero-labs/chispa/internal/worker"
	"github.com/chispero-labs/chispa/internal/workspace"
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
	// NoSandbox runs the agent directly on this computer. It can then do
	// everything the user can, so the mode is always worker.Ask.
	NoSandbox bool
	// Mode is when the worker asks for permission. Empty keeps what crisol's
	// configuration says.
	Mode worker.Mode
	// Model is what the worker should think with. Empty leaves it to the worker.
	Model string
	// Instructions go before the task, and are not part of its name.
	Instructions string
	// Ask answers requests for permission in the mode worker.Ask; nil refuses
	// them.
	Ask func(context.Context, worker.Question) string
}

// Result is what a worker changed.
type Result struct {
	Task          string
	Branch        string // empty when nothing changed
	Summary, Diff string
}

// Besides the events of package worker, Run reports these.
type (
	// Phase says what chispa itself is doing.
	Phase string
	// Notice is something that the user should know.
	Notice = worker.Notice
	// Folder is where the worker works.
	Folder string
)

// Run does the task. It returns a result, even together with an error, when
// there is work to keep. When ctx ends, it stops the worker and saves its work.
func Run(ctx context.Context, r Request, emit func(event any)) (*Result, error) {
	stop := func(folder string) error { return crisol.Stop(r.Worker, folder) }
	command := func(folder string) (*exec.Cmd, error) { return crisol.ACP(r.Worker, folder), nil }
	key, mode := r.Worker, r.Mode
	if r.NoSandbox {
		stop = func(string) error { return nil }
		command = func(folder string) (*exec.Cmd, error) { return localCommand(r.Worker, folder) }
		mode = worker.Ask
		key += "-no-sandbox" // never the folder that a sandbox shares
	}
	w, err := workspace.Open(r.Dir, key)
	if err != nil {
		return nil, err
	}
	defer w.Close()
	cmd, err := command(w.Folder)
	if err != nil {
		return nil, err
	}
	emit(Folder(w.Folder))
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

	if r.Instructions != "" {
		prompt = fmt.Sprintf("Instructions for all your work here:\n\n%s\n\nYour task:\n\n%s", r.Instructions, prompt)
	}

	emit(Phase("Preparing a copy of the project"))
	// Processes from the last task may still be running in the sandbox.
	if err := stop(w.Folder); err != nil {
		return nil, err
	}
	if err := rescue(w, r.Worker, emit); err != nil {
		return nil, err
	}
	if err := w.Fill(from, r.Task); err != nil {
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
	ask := func(q worker.Question) string {
		if r.Ask == nil {
			return ""
		}
		return r.Ask(ctx, q)
	}
	workErr := worker.Run(ctx, cmd, worker.Job{Folder: w.Folder, Task: prompt, Model: r.Model, Mode: mode}, func(event any) {
		if line, ok := event.(worker.Log); ok {
			fmt.Fprintln(log, line)
			last = append(last[max(0, len(last)-9):], string(line))
		}
		if m, ok := event.(worker.Model); ok {
			_ = w.SetModel(string(m)) // only shown the next time
		}
		emit(event)
	}, ask)
	// Forgetting this only makes the list of workers less exact.
	if signedOut := errors.Is(workErr, worker.ErrSignIn); signedOut || workErr == nil {
		_ = w.SetSignedIn(!signedOut)
	}
	switch {
	case errors.Is(workErr, worker.ErrSignIn) && r.NoSandbox:
		return nil, fmt.Errorf("%w; open %s yourself and sign in there", workErr, r.Worker)
	case errors.Is(workErr, worker.ErrSignIn):
		return nil, fmt.Errorf("%w; run: crisol login %s '%s'", workErr, r.Worker,
			strings.ReplaceAll(w.Folder, "'", `'\''`))
	case workErr != nil && ctx.Err() == nil && len(last) > 0:
		workErr = fmt.Errorf("%w\n\nLast messages (all in %s):\n  %s", workErr, w.Log, strings.Join(last, "\n  "))
	}

	// Save what there is, even if the worker did not finish.
	emit(Phase("Saving the result"))
	if err := stop(w.Folder); err != nil {
		return nil, errors.Join(workErr, notSaved(w, err))
	}
	result := &Result{Task: r.Task, Branch: branchName(r.Task)}
	changes, err := w.Save(result.Branch, message(r.Task, r.Worker))
	if err != nil {
		return nil, errors.Join(workErr, notSaved(w, err))
	}
	if n := len(changes.Ignored); n > 0 {
		names := strings.Join(changes.Ignored[:min(n, 4)], ", ")
		if n > 4 {
			names += fmt.Sprintf(" and %d more", n-4)
		}
		emit(Notice(worker.Clean("Not saved, because Git ignores them: " + names + ". They stay in " + w.Folder + " until this worker's next task.")))
	}
	if changes.Summary == "" {
		result.Branch = ""
	} else {
		result.Summary, result.Diff = worker.Clean(changes.Summary), worker.Clean(changes.Diff)
	}
	return result, workErr
}

// rescue saves work that an earlier task left behind, before it is replaced.
func rescue(w *workspace.Workspace, name string, emit func(any)) error {
	task, found, known, err := w.Unsaved()
	if err != nil || !found {
		return err
	}
	if known {
		branch := branchName("recovered " + task)
		changes, err := w.Save(branch, message("Recovered: "+task, name))
		if err == nil {
			if changes.Summary != "" {
				emit(Notice("An earlier task ended before its work was saved. It is now in the branch " + branch + "."))
			}
			return nil
		}
	}
	dir, err := w.SetAside()
	if err != nil {
		return fmt.Errorf("%s has unsaved work that could not be moved: %w", w.Folder, err)
	}
	emit(Notice("Files from an earlier task were not saved as a branch. They are now in " + dir + "."))
	return nil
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
	return "chispa/" + strings.TrimPrefix(strings.Trim(slug.String(), "-")+"-"+hex.EncodeToString(id), "-")
}

func message(task, worker string) string {
	subject, _, more := strings.Cut(task, "\n")
	if r := []rune(subject); len(r) > 72 {
		subject, more = string(r[:69])+"...", true
	}
	if more {
		subject += "\n\n" + task
	}
	return subject + "\n\nChispa-Worker: " + worker
}
