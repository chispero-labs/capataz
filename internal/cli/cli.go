// Package cli implements the capataz command line.
package cli

import (
	"fmt"
	"io"
)

const usage = `capataz directs a crew of coding agents.

Usage:
  capataz version   print the version
  capataz help      show this help
`

// Run executes a command and returns the process exit code.
func Run(args []string, version string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return 0
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	case "version", "--version":
		fmt.Fprintln(stdout, "capataz", version)
		return 0
	}
	fmt.Fprintf(stderr, "capataz: unknown command %q; run capataz help\n", args[0])
	return 2
}
