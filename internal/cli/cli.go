// Package cli implements the chispa command line.
package cli

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/chispero-labs/chispa/internal/crisol"
	"github.com/chispero-labs/chispa/internal/roster"
	"github.com/chispero-labs/chispa/internal/worker"
)

const usage = `chispa directs a crew of coding agents.

Usage:
  chispa [--no-sandbox]
                    open the full screen in this project
  chispa run [--plain] [--no-sandbox] [--mode auto|ask|skip] [--timeout 30m] <worker> "<task>"
                    give a worker a task; the result is a new branch
  chispa apply <task>
                    bring a result into your files, without committing it
  chispa discard <task>
                    delete a result's branch; <task> is the branch or a task ID
  chispa usage [claude|provider]
                    show what your Claude plan and API keys have used
  chispa mcp        let another agent lead: serve MCP on stdin and stdout
  chispa setup claude|opencode [--yes]
                    add chispa to Claude Code or OpenCode, so that it can lead
  chispa workers   list who can work for you: agents, and your worker files
  chispa doctor    check that everything is ready
  chispa version   print the version
  chispa help      show this help

--no-sandbox runs the worker directly on this computer, where it can do
everything you can. chispa explains the risks first.
`

// usageError is a mistake in how chispa was called.
type usageError string

func (e usageError) Error() string { return string(e) }

// Run executes a command and returns the process exit code.
func Run(args []string, version string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		if interactive(stdout) {
			return report(open(false, version, stdout), stderr)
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
		fmt.Fprintln(stdout, "chispa", version)
		return 0
	case "--no-sandbox":
		if len(args) == 1 {
			if !interactive(stdout) {
				return report(usageError("the full screen needs a terminal"), stderr)
			}
			return report(open(true, version, stdout), stderr)
		}
	case "run":
		return report(runTask(args[1:], version, stdout, stderr), stderr)
	case "apply", "discard":
		if len(args) != 2 || args[1] == "" || args[1][0] == '-' {
			return report(usageError(fmt.Sprintf("usage: chispa %s <branch or task ID>", args[0])), stderr)
		}
		if args[0] == "apply" {
			return report(apply(args[1], stdout), stderr)
		}
		return report(discard(args[1], stdout), stderr)
	case "setup":
		return report(setupLead(args[1:], os.Stdin, stdout), stderr)
	case "mcp":
		run = func(io.Writer) error { return serve(version, stderr) }
	case "usage":
		if len(args) > 2 {
			return report(usageError("usage: chispa usage [claude|provider]"), stderr)
		}
		return report(showUsage(args[1:], stdout, stderr), stderr)
	case "workers":
		run = listWorkers
	case "doctor":
		run = doctor
	default:
		return report(usageError(fmt.Sprintf("unknown command %q; run chispa help", args[0])), stderr)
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
	fmt.Fprintln(stderr, "chispa:", err)
	var usage usageError
	if errors.As(err, &usage) {
		return 2
	}
	return 1
}

func showUsage(what []string, stdout, stderr io.Writer) error {
	fmt.Fprintln(stderr, "chispa: asking the providers; the first time is slow")
	out, err := crisol.Usage(what...)
	if out != "" {
		fmt.Fprintln(stdout, worker.Clean(out))
	}
	return err
}

func listWorkers(out io.Writer) error {
	names, err := crisol.Agents()
	if err != nil {
		return err
	}
	list, err := roster.Load(names)
	for _, w := range list {
		switch {
		case w.Name == w.Agent:
			fmt.Fprintln(out, w.Name)
		case w.Model != "":
			fmt.Fprintf(out, "%s (%s, %s): %s\n", w.Name, w.Agent, w.Model, w.Description)
		default:
			fmt.Fprintf(out, "%s (%s): %s\n", w.Name, w.Agent, w.Description)
		}
	}
	return err
}
