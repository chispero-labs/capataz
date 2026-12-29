// Package cli implements the cedalion command line.
package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/chispero-labs/cedalion/internal/crisol"
)

const usage = `cedalion directs a crew of coding agents.

Usage:
  cedalion [--no-sandbox]
                    open the full screen in this project
  cedalion run [--plain] [--no-sandbox] [--timeout 30m] <worker> "<task>"
                    give a worker a task; the result is a new branch
  cedalion workers   list the agents that can work for you
  cedalion doctor    check that everything is ready
  cedalion version   print the version
  cedalion help      show this help

--no-sandbox runs the worker directly on this computer, where it can do
everything you can. cedalion explains the risks first.
`

// usageError is a mistake in how cedalion was called.
type usageError string

func (e usageError) Error() string { return string(e) }

// Run executes a command and returns the process exit code.
func Run(args []string, version string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		if interactive(stdout) {
			return report(open(false, stdout), stderr)
		}
		fmt.Fprint(stdout, usage)
		return 0
	}
	var run func(io.Writer) error
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	case "version", "--version":
		fmt.Fprintln(stdout, "cedalion", version)
		return 0
	case "--no-sandbox":
		if len(args) == 1 {
			if !interactive(stdout) {
				return report(usageError("the full screen needs a terminal"), stderr)
			}
			return report(open(true, stdout), stderr)
		}
	case "run":
		return report(runTask(args[1:], stdout, stderr), stderr)
	case "workers":
		run = listWorkers
	case "doctor":
		run = doctor
	default:
		return report(usageError(fmt.Sprintf("unknown command %q; run cedalion help", args[0])), stderr)
	}
	if len(args) > 1 {
		return report(usageError(fmt.Sprintf("unexpected argument %q", args[1])), stderr)
	}
	return report(run(stdout), stderr)
}

// report prints err and returns the exit code for it.
func report(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	fmt.Fprintln(stderr, "cedalion:", err)
	var usage usageError
	if errors.As(err, &usage) {
		return 2
	}
	return 1
}

func listWorkers(out io.Writer) error {
	names, err := crisol.Agents()
	if err != nil {
		return err
	}
	for _, n := range names {
		fmt.Fprintln(out, n)
	}
	return nil
}
