package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/term"

	"github.com/chispero-labs/chispa/internal/crisol"
	"github.com/chispero-labs/chispa/internal/roster"
	"github.com/chispero-labs/chispa/internal/site"
	"github.com/chispero-labs/chispa/internal/task"
	"github.com/chispero-labs/chispa/internal/ui"
	"github.com/chispero-labs/chispa/internal/worker"
)

const (
	runUsage       = `usage: chispa run [--plain] [--no-sandbox] [--mode auto|ask|skip] [--timeout 30m] <worker> "<task>"`
	defaultTimeout = 30 * time.Minute
)

// runTask gives one task to one worker, on a full screen if there is a
// terminal. In plain text, progress goes to stderr and the result to stdout.
func runTask(args []string, version string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	timeout := flags.Duration("timeout", defaultTimeout, "")
	plain := flags.Bool("plain", false, "")
	noSandbox := flags.Bool("no-sandbox", false, "")
	mode := flags.String("mode", "", "")
	if err := flags.Parse(args); err != nil {
		return usageError(runUsage)
	}
	r := task.Request{Dir: ".", Worker: flags.Arg(0), Task: strings.TrimSpace(flags.Arg(1)), Timeout: *timeout, NoSandbox: *noSandbox, Mode: worker.Mode(*mode)}
	if flags.NArg() != 2 || r.Task == "" || r.Timeout <= 0 {
		return usageError(runUsage)
	}
	full := !*plain && interactive(stdout)
	switch {
	case r.Mode != "" && !slices.Contains(worker.Modes, r.Mode):
		return usageError(fmt.Sprintf("unknown mode %q; choose from auto, ask, skip", r.Mode))
	case r.NoSandbox && r.Mode != "" && r.Mode != worker.Ask:
		return usageError("without a sandbox, the mode is always ask")
	case r.Mode == worker.Ask && !r.NoSandbox && !full:
		return usageError("nobody can answer in plain text; --mode ask needs the full screen")
	}
	names, err := workers(r.NoSandbox)
	if err != nil {
		return err
	}
	who, err := roster.Find(names, r.Worker)
	if err != nil {
		return usageError(err.Error())
	}
	r.Worker, r.Model, r.Instructions = who.Agent, who.Model, who.Instructions
	if full {
		return show(r, who.Name, names, version, stdout)
	}

	if r.NoSandbox {
		fmt.Fprintf(stderr, "%s\nNobody can answer in plain text, so every question gets a no.\n\n", task.Risks)
	}
	ctx, interrupt := context.WithCancelCause(context.Background())
	defer interrupt(nil)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	go func() {
		select {
		case <-signals:
			signal.Stop(signals) // a second Ctrl-C ends chispa at once
			interrupt(errors.New("interrupted"))
		case <-ctx.Done():
		}
	}()
	var spent worker.Spend
	print := ui.Plain(stderr)
	result, err := task.Run(ctx, r, func(event any) {
		if s, ok := event.(worker.Spend); ok {
			spent = s
		}
		print(event)
	})
	if s := spent.String(); s != "" {
		fmt.Fprintln(stderr, "chispa: this task used", s)
	}
	if result != nil {
		if result.Branch == "" {
			fmt.Fprintln(stdout, "No changes.")
		} else {
			printResult(stdout, *result)
		}
	}
	return err
}

// open starts the full screen without a task.
func open(noSandbox bool, version string, stdout io.Writer) error {
	names, err := workers(noSandbox)
	if err != nil {
		return err
	}
	if len(names) == 0 {
		return errors.New("crisol has no agents")
	}
	return show(task.Request{Dir: ".", Timeout: defaultTimeout, NoSandbox: noSandbox}, "", names, version, stdout)
}

// workers lists the agents that can work. Without a sandbox, crisol does not
// need to be installed.
func workers(noSandbox bool) ([]string, error) {
	if noSandbox {
		return task.LocalWorkers(), nil
	}
	return crisol.Agents()
}

func show(r task.Request, name string, workers []string, version string, stdout io.Writer) error {
	dir, err := filepath.Abs(r.Dir)
	if err != nil {
		return err
	}
	outcome, err := ui.Show(ui.Options{Version: version, Dir: dir, Project: filepath.Base(dir), Workers: workers, Request: r, Name: name, Run: task.Run,
		Site: site.Site{Workers: workers, Dir: dir}, Installed: task.Installed})
	// The screen is gone, so repeat what the user needs afterwards.
	for _, result := range outcome.Results {
		printResult(stdout, result)
	}
	return errors.Join(outcome.Err, err)
}

func printResult(out io.Writer, r task.Result) {
	fmt.Fprintf(out, "%s\n\nBranch: %s\nReview: git diff HEAD...%[2]s\nUse:    chispa apply %[2]s\n", r.Summary, r.Branch)
}

func interactive(stdout io.Writer) bool {
	f, ok := stdout.(*os.File)
	return ok && term.IsTerminal(f.Fd()) && term.IsTerminal(os.Stdin.Fd())
}
