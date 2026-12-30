package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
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

// setupLead registers chispa with an agent that can lead, after showing how.
func setupLead(args []string, stdin *os.File, stdout io.Writer) error {
	yes := len(args) == 2 && args[1] == "--yes"
	if len(args) == 0 || args[0] != "claude" || len(args) > 1 && !yes {
		return usageError("usage: chispa setup claude [--yes]")
	}
	path, err := self()
	if err != nil {
		return err
	}
	claude, err := exec.LookPath("claude")
	if err != nil {
		return errors.New("Claude Code is not installed; see https://code.claude.com/docs/en/setup")
	}
	add := []string{"mcp", "add", "--scope", "user", "chispa", "--", path, "mcp"}
	fmt.Fprintf(stdout, `This adds chispa to your Claude Code settings, for all your projects:

  claude mcp add --scope user chispa -- '%s' mcp

Claude Code can then give tasks to your other agents. They work in sandboxes and
use their own plans or API keys. To undo it: claude mcp remove --scope user chispa

`, strings.ReplaceAll(path, "'", `'\''`))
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
	out, err := exec.Command(claude, add...).CombinedOutput()
	text := strings.TrimSpace(worker.Clean(string(out)))
	if err != nil {
		return fmt.Errorf("claude mcp add: %w\n%s", err, text)
	}
	fmt.Fprintf(stdout, "%s\nStart Claude Code again in a project and ask it to delegate a task with chispa.\n", text)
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
