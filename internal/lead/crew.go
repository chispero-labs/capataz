// Package lead lets another agent, the lead, give tasks to workers over MCP.
package lead

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/chispero-labs/chispa/internal/task"
	"github.com/chispero-labs/chispa/internal/ui"
	"github.com/chispero-labs/chispa/internal/worker"
	"github.com/chispero-labs/chispa/internal/workspace"
)

// maxText limits what a worker can add to the lead's context at once.
const maxText = 8000

var (
	errCancelled = errors.New("cancelled by the lead")
	errClosed    = errors.New("the lead closed chispa")
)

// crew runs the lead's tasks in one project, one at a time.
type crew struct {
	dir     string
	mu      sync.Mutex
	current *job // the last one started; it may have ended
	closed  bool
}

type job struct {
	cancel context.CancelCauseFunc
	done   chan struct{}
	mu     sync.Mutex
	task   Task
}

func (j *job) snapshot() Task {
	j.mu.Lock()
	defer j.mu.Unlock()
	t := j.task
	t.Notices = slices.Clone(t.Notices)
	return t
}

func (j *job) running() bool {
	select {
	case <-j.done:
		return false
	default:
		return true
	}
}

// store finds the project each time, because it may become a repository later.
func (c *crew) store() (store, error) {
	dir, err := workspace.Tasks(c.dir)
	return store{dir}, err
}

// start begins a task and returns without waiting for it.
func (c *crew) start(name string, r task.Request, continues string) (Task, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return Task{}, errClosed
	}
	if c.current != nil && c.current.running() {
		t := c.current.snapshot()
		return Task{}, fmt.Errorf("%s is still working on task %s; wait for its result or cancel it", t.Worker, t.ID)
	}
	s, err := c.store()
	if err != nil {
		return Task{}, err
	}
	if continues != "" {
		p, err := s.load(continues)
		switch {
		case err != nil:
			return Task{}, err
		case p.Branch == "":
			return Task{}, fmt.Errorf("task %s has no branch to continue from", continues)
		}
		r.Previous = &task.Result{Task: p.Task, Branch: p.Branch}
	}
	j := &job{done: make(chan struct{}), task: Task{Worker: name, Agent: r.Worker, Task: r.Task, Continues: continues, State: Working, Started: time.Now().Round(time.Second)}}
	lock, err := s.create(&j.task)
	if err != nil {
		return Task{}, err
	}
	log, err := os.OpenFile(j.task.Log, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		lock.Close()
		return Task{}, err
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	j.cancel = cancel
	c.current = j
	started := j.snapshot()
	go func() {
		defer close(j.done)
		defer lock.Close()
		defer log.Close()
		defer cancel(nil)
		write := ui.Plain(log)
		record := j.recorder()
		result, err := task.Run(ctx, r, func(event any) {
			write(event)
			record(event)
		})
		j.finish(result, err, context.Cause(ctx))
		if err := s.save(j.snapshot()); err != nil {
			j.mu.Lock()
			j.task.Notices = append(j.task.Notices, "This record could not be saved: "+err.Error())
			j.mu.Unlock()
		}
	}()
	return started, nil
}

// recorder keeps what the lead needs from a worker's events.
func (j *job) recorder() func(event any) {
	acted := false
	return func(event any) {
		j.mu.Lock()
		defer j.mu.Unlock()
		switch e := event.(type) {
		case task.Phase:
			j.task.Activity = string(e)
		case worker.Notice:
			j.task.Notices = append(j.task.Notices, string(e))
		case worker.Model:
			j.task.Model = string(e)
		case worker.Spend:
			j.task.Cost = e.String()
		case worker.Text:
			if e.Thought {
				j.task.Activity = "Thinking"
				return
			}
			if acted { // only the last message, not those between actions
				j.task.Message, acted = "", false
			}
			j.task.Message = tail(j.task.Message + e.Text)
			j.task.Activity = "Writing"
		case worker.Tool:
			acted = true
			j.task.Activity = head(strings.TrimSpace(e.Title), 200)
			if e.Command != "" {
				j.task.Activity = head("$ "+e.Command, 200)
			}
		}
	}
}

func (j *job) finish(r *task.Result, err, cause error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	t := &j.task
	now := time.Now().Round(time.Second)
	t.Ended, t.Activity = &now, ""
	switch {
	case err == nil:
		t.State = Done
	case errors.Is(cause, errCancelled) || errors.Is(cause, errClosed):
		t.State = Cancelled
	default:
		t.State = Failed
	}
	if err != nil {
		t.Error = tail(worker.Clean(err.Error()))
	}
	if r != nil && r.Branch != "" {
		t.Branch, t.Summary = r.Branch, head(r.Summary, maxText)
		t.Review = "git diff HEAD..." + r.Branch
	}
}

// get returns a task as it is now.
func (c *crew) get(id string) (Task, error) {
	if j := c.job(id); j != nil {
		return j.snapshot(), nil
	}
	s, err := c.store()
	if err != nil {
		return Task{}, err
	}
	return s.load(id)
}

// job returns the task if this chispa started it last.
func (c *crew) job(id string) *job {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current != nil && c.current.snapshot().ID == id {
		return c.current
	}
	return nil
}

// latest returns the newest tasks in the project.
func (c *crew) latest(n int) ([]Task, error) {
	s, err := c.store()
	if err != nil {
		return nil, err
	}
	tasks, err := s.latest(n)
	for i, t := range tasks {
		if j := c.job(t.ID); j != nil { // newer than its record
			tasks[i] = j.snapshot()
		}
	}
	return tasks, err
}

// wait returns the task when it ends, or as it is after a time.
func (c *crew) wait(ctx context.Context, id string, limit time.Duration) (Task, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if j := c.job(id); j != nil {
		select {
		case <-j.done:
		case <-ctx.Done():
		}
		return j.snapshot(), nil
	}
	// Another chispa may be working on it.
	for {
		t, err := c.get(id)
		if err != nil || t.State != Working {
			return t, err
		}
		select {
		case <-time.After(time.Second):
		case <-ctx.Done():
			return t, nil
		}
	}
}

// cancel asks the worker to stop. Its work is still saved.
func (c *crew) cancel(id string) (Task, error) {
	if j := c.job(id); j != nil {
		if j.running() {
			j.cancel(errCancelled)
			j.mu.Lock()
			j.task.Activity = "Stopping"
			j.mu.Unlock()
		}
		return j.snapshot(), nil
	}
	t, err := c.get(id)
	if err == nil && t.State == Working {
		err = fmt.Errorf("task %s was started from another session, so it can only be cancelled there", id)
	}
	return t, err
}

// close stops the current task and waits until its work is saved.
func (c *crew) close() {
	c.mu.Lock()
	c.closed = true
	j := c.current
	c.mu.Unlock()
	if j != nil {
		j.cancel(errClosed)
		<-j.done
	}
}

func head(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	for limit > 0 && !utf8.RuneStart(s[limit]) {
		limit--
	}
	return s[:limit] + "\n[...]"
}

func tail(s string) string {
	const cut = "[...]\n"
	if len(s) <= maxText {
		return s
	}
	i := len(s) - maxText + len(cut)
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return cut + s[i:]
}
