// Package roster reads the worker files, in which the user describes workers
// for certain kinds of tasks.
package roster

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/chispero-labs/chispa/internal/worker"
)

// Worker is somebody who can do a task: an agent, or an agent as a worker file
// describes it.
type Worker struct {
	Name         string
	Agent        string // what runs it, such as claude
	Description  string
	Model        string // empty leaves the choice to the agent
	Instructions string // for every task
}

// Dir is where the user keeps the worker files. It is never inside a project,
// because workers can change those files.
func Dir() (string, error) {
	if d := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "chispa", "workers"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "chispa", "workers"), nil
}

// Load returns the workers from the files, and then the agents themselves. Files
// with mistakes are left out and explained in the error.
func Load(agents []string) ([]Worker, error) {
	list, err := files(agents)
	for _, a := range agents {
		list = append(list, Worker{Name: a, Agent: a})
	}
	return list, err
}

// Find returns the worker with a name.
func Find(agents []string, name string) (Worker, error) {
	list, err := Load(agents)
	var names []string
	for _, w := range list {
		if w.Name == name {
			return w, nil // mistakes in other files do not matter
		}
		names = append(names, w.Name)
	}
	return Worker{}, errors.Join(fmt.Errorf("unknown worker %q; choose from %s", name, strings.Join(names, ", ")), err)
}

func files(agents []string) ([]Worker, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var list []Worker
	var problems []error
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".md")
		if !ok || strings.HasPrefix(name, ".") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		b, err := os.ReadFile(path)
		var w Worker
		if err == nil {
			w, err = parse(name, string(b))
		}
		switch {
		case err != nil:
		case slices.Contains(agents, w.Name):
			err = fmt.Errorf("%s is already the name of an agent; choose another name", w.Name)
		case !slices.Contains(agents, w.Agent):
			err = fmt.Errorf("unknown worker %q; choose from %s", w.Agent, strings.Join(agents, ", "))
		case slices.ContainsFunc(list, func(o Worker) bool { return o.Name == w.Name }):
			err = fmt.Errorf("another file already describes %s", w.Name)
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", path, err))
			continue
		}
		list = append(list, w)
	}
	return list, errors.Join(problems...)
}

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// parse reads settings between two lines of ---, one on each line, and then the
// instructions. That is the part of YAML that such a file needs.
func parse(name, text string) (Worker, error) {
	w := Worker{Name: name}
	text = strings.TrimPrefix(strings.ReplaceAll(text, "\r\n", "\n"), "\ufeff")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return w, errors.New("the first line must be ---")
	}
	head, body, ok := strings.Cut("\n"+rest, "\n---\n")
	if !ok {
		if head, ok = strings.CutSuffix("\n"+rest, "\n---"); !ok {
			return w, errors.New("the settings must end with a line ---")
		}
	}
	fields := map[string]*string{"name": &w.Name, "description": &w.Description, "worker": &w.Agent, "model": &w.Model}
	seen := map[string]bool{}
	for line := range strings.SplitSeq(head, "\n") {
		if t := strings.TrimSpace(line); t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		field := fields[key]
		switch {
		case !ok || field == nil:
			return w, fmt.Errorf("cannot read %q; the settings are name, description, worker and model, each on one line", worker.Clean(line))
		case seen[key]:
			return w, fmt.Errorf("%s is there twice", key)
		}
		seen[key] = true
		value = strings.TrimSpace(worker.Clean(value))
		if n := len(value); n > 1 && (value[0] == '"' || value[0] == '\'') && value[n-1] == value[0] {
			value = value[1 : n-1]
		}
		if value == "" || strings.ContainsRune("|>", rune(value[0])) {
			return w, fmt.Errorf("%s needs a value on the same line", key)
		}
		*field = value
	}
	switch {
	case !validName.MatchString(w.Name):
		return w, fmt.Errorf("the name %q may only have small letters, digits and hyphens, at most 40", w.Name)
	case w.Agent == "":
		return w, errors.New("worker is missing: the agent that does the work, such as claude")
	case w.Description == "":
		return w, errors.New("description is missing: it tells the lead when to choose this worker")
	}
	w.Instructions = strings.TrimSpace(worker.Clean(body))
	return w, nil
}
