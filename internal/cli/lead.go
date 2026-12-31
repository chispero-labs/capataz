package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/charmbracelet/x/term"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/chispero-labs/chispa/internal/lead"
	"github.com/chispero-labs/chispa/internal/worker"
)

// serve lets a lead use chispa over stdin and stdout. Nothing else may write to
// stdout meanwhile.
func serve(version string, stderr io.Writer) error {
	dir, err := filepath.Abs(".")
	if err != nil {
		return err
	}
	if term.IsTerminal(os.Stdin.Fd()) {
		fmt.Fprintln(stderr, "chispa: waiting for an MCP client; to add chispa to Claude Code, run: chispa setup claude")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return lead.Serve(ctx, dir, version, &mcp.StdioTransport{})
}

// leads are the agents that chispa can register itself with. Their own commands
// change their settings.
var leads = map[string]struct {
	name, install string
	add           []string // followed by chispa's command
	again, undo   string
	check         func(program string) error
}{
	"claude": {
		name: "Claude Code", install: "https://code.claude.com/docs/en/setup",
		add:  []string{"mcp", "add", "--scope", "user", "chispa", "--"},
		undo: "To undo it: claude mcp remove --scope user chispa",
	},
	"opencode": {
		name: "OpenCode", install: "https://opencode.ai/docs",
		add:   []string{"mcp", "add", "--global", "chispa", "--"},
		again: "It replaces a server named chispa, if there is one.",
		undo:  `To undo it, delete "chispa" from ~/.config/opencode/opencode.json`,
		check: checkOpenCode,
	},
}

// setupLead registers chispa with an agent that can lead, after showing how.
func setupLead(args []string, stdin *os.File, stdout io.Writer) error {
	yes := len(args) == 2 && args[1] == "--yes"
	if len(args) == 0 || len(args) > 1 && !yes {
		return usageError(setupUsage)
	}
	l, ok := leads[args[0]]
	if !ok {
		return usageError(setupUsage)
	}
	path, err := self()
	if err != nil {
		return err
	}
	program, err := exec.LookPath(args[0])
	if err != nil {
		return fmt.Errorf("%s is not installed; see %s", l.name, l.install)
	}
	if l.check != nil {
		if err := l.check(program); err != nil {
			return err
		}
	}
	fmt.Fprintf(stdout, `This adds chispa to your %s settings, for all your projects:

  %s %s '%s' mcp

%s can then give tasks to your other agents. They work in sandboxes and use
their own plans or API keys. %s

`, l.name, args[0], strings.Join(l.add, " "), strings.ReplaceAll(path, "'", `'\''`), l.name, strings.TrimSpace(l.again+"\n"+l.undo))
	if !yes {
		if !term.IsTerminal(stdin.Fd()) {
			return usageError("nobody can confirm this without a terminal; add --yes")
		}
		fmt.Fprint(stdout, "Add it? [y/N] ")
		answer, _ := bufio.NewReader(stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" {
			fmt.Fprintln(stdout, "Nothing changed.")
			return nil
		}
	}
	out, err := exec.Command(program, append(slices.Clone(l.add), path, "mcp")...).CombinedOutput()
	text := strings.TrimSpace(worker.Clean(string(out)))
	if err != nil {
		return fmt.Errorf("%s mcp add: %w\n%s", args[0], err, text)
	}
	fmt.Fprintf(stdout, "%s\nStart %s again in a project and ask it to delegate a task with chispa.\n", text, l.name)
	return nil
}

const setupUsage = "usage: chispa setup claude|opencode [--yes]"

// checkOpenCode fails for version 1, which only adds servers in a dialog.
func checkOpenCode(program string) error {
	out, err := exec.Command(program, "--version").Output()
	if err != nil {
		return fmt.Errorf("opencode --version: %w", err)
	}
	version := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(string(out)), "opencode "), "v")
	major, _, _ := strings.Cut(version, ".")
	if n, err := strconv.Atoi(major); err == nil && n < 2 {
		return fmt.Errorf("this needs OpenCode 2, and you have %s; run: opencode upgrade", worker.Clean(version))
	}
	return nil
}

// self returns the path to register. It prefers the one in PATH, which stays the
// same after an upgrade.
func self() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	found, err := exec.LookPath("chispa")
	if err != nil {
		return path, nil
	}
	a, errA := os.Stat(path)
	b, errB := os.Stat(found)
	if errA == nil && errB == nil && os.SameFile(a, b) {
		return filepath.Abs(found)
	}
	return path, nil
}
