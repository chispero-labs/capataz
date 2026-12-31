package lead

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/chispero-labs/chispa/internal/workspace"
)

// State says how far a task is.
type State string

const (
	Working   State = "working"
	Done      State = "done"
	Failed    State = "failed"
	Cancelled State = "cancelled"
	// Interrupted means that chispa ended before the task did.
	Interrupted State = "interrupted"
)

// Task is what chispa keeps about a task, and tells the lead.
type Task struct {
	ID        string     `json:"task_id"`
	Worker    string     `json:"worker"`
	Agent     string     `json:"agent" jsonschema:"what runs the worker"`
	Model     string     `json:"model,omitempty"`
	Task      string     `json:"task"`
	Continues string     `json:"continues,omitempty" jsonschema:"the earlier task that this one started from"`
	State     State      `json:"state" jsonschema:"working, done, failed, cancelled or interrupted"`
	Started   time.Time  `json:"started"`
	Ended     *time.Time `json:"ended,omitempty"`
	Activity  string     `json:"activity,omitempty" jsonschema:"what is happening now"`
	Blocked   []string   `json:"blocked,omitempty" jsonschema:"connections that the sandbox was refused; only the user can allow them"`
	Branch    string     `json:"branch,omitempty" jsonschema:"the branch with the changes; without it, nothing changed or nothing was saved"`
	Review    string     `json:"review,omitempty" jsonschema:"a command that shows the changes"`
	Summary   string     `json:"summary,omitempty" jsonschema:"the changed files"`
	Message   string     `json:"message,omitempty" jsonschema:"the last thing the worker said"`
	Cost      string     `json:"cost,omitempty" jsonschema:"the worker's own estimate"`
	Notices   []string   `json:"notices,omitempty"`
	Error     string     `json:"error,omitempty"`
	Log       string     `json:"log,omitempty" jsonschema:"a file with everything the worker did"`
}

// store keeps each task in its own folder: a record, a log, and a lock that is
// held while the task runs.
type store struct{ dir string }

func (s store) file(id, name string) string { return filepath.Join(s.dir, id, name) }

// create reserves a folder for a new task. Closing the lock releases it.
func (s store) create(t *Task) (lock *os.File, err error) {
	random := make([]byte, 3)
	_, _ = rand.Read(random) // never fails
	t.ID = t.Started.UTC().Format("20060102-150405-") + hex.EncodeToString(random)
	t.Log = s.file(t.ID, "log")
	if err := os.Mkdir(filepath.Join(s.dir, t.ID), 0o700); err != nil {
		return nil, err
	}
	lock, err = os.OpenFile(s.file(t.ID, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		err = s.save(*t)
	}
	if err != nil {
		lock.Close()
		return nil, err
	}
	return lock, nil
}

func (s store) save(t Task) error {
	b, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.file(t.ID, "task.json.new")
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.file(t.ID, "task.json"))
}

var validID = regexp.MustCompile(`^\d{8}-\d{6}-[0-9a-f]{6}$`)

func (s store) load(id string) (Task, error) {
	unknown := fmt.Errorf("there is no task %q in this project", id)
	if !validID.MatchString(id) { // it becomes a path
		return Task{}, unknown
	}
	t, err := s.read(id)
	if errors.Is(err, fs.ErrNotExist) {
		return t, unknown
	}
	if err != nil || t.State != Working || s.running(id) {
		return t, err
	}
	// It may have ended just before its lock was tried.
	if t, err = s.read(id); err == nil && t.State == Working {
		t.State = Interrupted
		t.Error = "chispa ended before this task did. The worker's next task in this project first saves the unfinished work as a branch."
	}
	return t, err
}

func (s store) read(id string) (t Task, err error) {
	b, err := os.ReadFile(s.file(id, "task.json"))
	if err != nil {
		return t, err
	}
	if err := json.Unmarshal(b, &t); err != nil {
		return t, fmt.Errorf("%s: %w", s.file(id, "task.json"), err)
	}
	return t, nil
}

// running reports whether some chispa still works on a task.
func (s store) running(id string) bool {
	lock, err := os.Open(s.file(id, "lock"))
	if err != nil {
		return false
	}
	defer lock.Close()
	return syscall.Flock(int(lock.Fd()), syscall.LOCK_SH|syscall.LOCK_NB) != nil
}

// latest returns up to n tasks, the newest first.
func (s store) latest(n int) ([]Task, error) {
	entries, err := os.ReadDir(s.dir) // sorted by name, so by time
	if err != nil {
		return nil, err
	}
	tasks := []Task{}
	for _, e := range slices.Backward(entries) {
		if len(tasks) == n {
			break
		}
		// A folder without a readable record should not hide the others.
		if t, err := s.load(e.Name()); err == nil {
			tasks = append(tasks, t)
		}
	}
	return tasks, nil
}

// Branch returns the branch of a result in the project that contains dir. The
// name is a task's ID, or the branch itself with or without "chispa/".
func Branch(dir, name string) (string, error) {
	if !validID.MatchString(name) {
		return "chispa/" + strings.TrimPrefix(name, "chispa/"), nil
	}
	tasks, err := workspace.Tasks(dir)
	if err != nil {
		return "", err
	}
	t, err := store{tasks}.load(name)
	switch {
	case err != nil:
		return "", err
	case t.State == Working:
		return "", fmt.Errorf("%s is still working on task %s", t.Worker, name)
	case t.Branch == "":
		return "", fmt.Errorf("task %s has no branch, because nothing changed or nothing was saved", name)
	}
	return t.Branch, nil
}
