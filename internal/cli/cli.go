// Package cli implements the capataz command line.
package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/chispero-labs/capataz/internal/crisol"
)

const usage = `capataz directs a crew of coding agents.

Usage:
  capataz           open the full screen in this project
  capataz run [--plain] [--timeout 30m] <worker> "<task>"
                    give a worker a task; the result is a new branch
  capataz workers   list the agents that can work for you
  capataz doctor    check that everything is ready
  capataz version   print the version
  capataz help      show this help
`

// usageError is a mistake in how capataz was called.
type usageError string

func (e usageError) Error() string { return string(e) }

// Run executes a command and returns the process exit code.
func Run(args []string, version string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		if interactive(stdout) {
			return report(open(stdout), stderr)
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
		fmt.Fprintln(stdout, "capataz", version)
		return 0
	case "run":
		return report(runTask(args[1:], stdout, stderr), stderr)
	case "workers":
		run = workers
	case "doctor":
		run = doctor
	default:
		return report(usageError(fmt.Sprintf("unknown command %q; run capataz help", args[0])), stderr)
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
	fmt.Fprintln(stderr, "capataz:", err)
	var usage usageError
	if errors.As(err, &usage) {
		return 2
	}
	return 1
}

func workers(out io.Writer) error {
	names, err := crisol.Agents()
	if err != nil {
		return err
	}
	for _, n := range names {
		fmt.Fprintln(out, n)
	}
	return nil
}
