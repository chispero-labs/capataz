// Package cli implements the capataz command line.
package cli

import (
	"fmt"
	"io"

	"github.com/chispero-labs/capataz/internal/crisol"
)

const usage = `capataz directs a crew of coding agents.

Usage:
  capataz workers   list the agents that can work for you
  capataz doctor    check that everything is ready
  capataz version   print the version
  capataz help      show this help
`

// Run executes a command and returns the process exit code.
func Run(args []string, version string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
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
	case "workers":
		run = workers
	case "doctor":
		run = doctor
	default:
		fmt.Fprintf(stderr, "capataz: unknown command %q; run capataz help\n", args[0])
		return 2
	}
	if len(args) > 1 {
		fmt.Fprintf(stderr, "capataz: unexpected argument %q\n", args[1])
		return 2
	}
	if err := run(stdout); err != nil {
		fmt.Fprintln(stderr, "capataz:", err)
		return 1
	}
	return 0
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
