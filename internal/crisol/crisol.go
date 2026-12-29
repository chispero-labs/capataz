// Package crisol calls the crisol command, which runs workers in sandboxes.
package crisol

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// MinVersion is the first crisol whose Claude sandboxes include an ACP adapter.
const MinVersion = "0.1.1"

// Agents lists the agents that crisol can run.
func Agents() ([]string, error) {
	out, err := output("agents")
	return strings.Fields(out), err
}

// Version returns the installed version, such as 0.1.2, or dev for a crisol
// built from source.
func Version() (string, error) {
	out, err := output("version")
	if err != nil {
		return "", err
	}
	v, ok := strings.CutPrefix(out, "crisol ")
	if !ok {
		return "", fmt.Errorf("unexpected output from crisol version: %q", out)
	}
	return v, nil
}

// CheckVersion fails when v is older than MinVersion. It accepts versions that
// are not numbers, because those are built from source.
func CheckVersion(v string) error {
	got, ok := parse(v)
	if !ok {
		return nil
	}
	want, _ := parse(MinVersion)
	for i := range want {
		if got[i] != want[i] {
			if got[i] < want[i] {
				return fmt.Errorf("cedalion needs crisol %s or later", MinVersion)
			}
			return nil
		}
	}
	return nil
}

// parse reads major.minor.patch and ignores any pre-release suffix.
func parse(v string) (n [3]int, ok bool) {
	v, _, _ = strings.Cut(v, "-")
	parts := strings.Split(v, ".")
	if len(parts) != len(n) {
		return n, false
	}
	for i, p := range parts {
		var err error
		if n[i], err = strconv.Atoi(p); err != nil {
			return n, false
		}
	}
	return n, true
}

// Doctor runs crisol's own checks. On failure it also returns their output.
func Doctor() (string, error) {
	out, err := exec.Command("crisol", "doctor").CombinedOutput()
	return strings.TrimSpace(string(out)), explain("doctor", nil, err)
}

func output(args ...string) (string, error) {
	out, err := exec.Command("crisol", args...).Output()
	var exit *exec.ExitError
	var stderr []byte
	if errors.As(err, &exit) {
		stderr = exit.Stderr
	}
	return strings.TrimSpace(string(out)), explain(args[0], stderr, err)
}

func explain(command string, stderr []byte, err error) error {
	switch msg := strings.TrimSpace(string(stderr)); {
	case err == nil:
		return nil
	case errors.Is(err, exec.ErrNotFound):
		return errors.New("crisol is not installed; see https://github.com/chispero-labs/crisol#install")
	case msg != "":
		return fmt.Errorf("crisol %s: %s", command, strings.TrimPrefix(msg, "crisol: "))
	default:
		return fmt.Errorf("crisol %s: %w", command, err)
	}
}

// ACP returns a command that serves an agent over ACP, in the sandbox for
// folder. It creates the sandbox if there is none.
func ACP(agent, folder string) *exec.Cmd {
	return exec.Command("crisol", "acp", agent, "--project", folder)
}

// Stop stops the agent's sandbox for folder, if it is running. That ends every
// process inside, so nothing there can change the folder afterwards.
func Stop(agent, folder string) error {
	list, err := output("ls")
	if err != nil {
		return err
	}
	if !running(list, agent, folder) {
		return nil
	}
	_, err = output("stop", agent, folder)
	return err
}

// running reads the table that crisol ls prints: agent, status, folder, name.
func running(list, agent, folder string) bool {
	for line := range strings.Lines(list) {
		var cells []string
		for c := range strings.SplitSeq(line, "   ") {
			if c = strings.TrimSpace(c); c != "" {
				cells = append(cells, c)
			}
		}
		if len(cells) == 4 && cells[0] == agent && cells[2] == folder {
			return cells[1] != "stopped"
		}
	}
	return false
}
