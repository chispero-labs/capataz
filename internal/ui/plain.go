package ui

import (
	"fmt"
	"io"
	"strings"

	"github.com/chispero-labs/cedalion/internal/task"
	"github.com/chispero-labs/cedalion/internal/worker"
)

// Plain returns a function that writes events as simple text, for scripts and
// logs.
func Plain(out io.Writer) func(event any) {
	open := false // the last line has no newline yet
	started := map[string]bool{}
	print := func(format string, a ...any) {
		if open {
			fmt.Fprintln(out)
			open = false
		}
		fmt.Fprintf(out, format+"\n", a...)
	}
	return func(event any) {
		switch e := event.(type) {
		case task.Phase:
			print("cedalion: %s", e)
		case task.Notice:
			print("cedalion: %s", e)
		case worker.Text:
			if !e.Thought && e.Text != "" {
				fmt.Fprint(out, e.Text)
				open = !strings.HasSuffix(e.Text, "\n")
			}
		case worker.Tool:
			if !started[e.ID] && (e.Known || e.Done) {
				started[e.ID] = true
				if e.Command != "" {
					print("> $ %s", e.Command)
				} else {
					print("> %s", e.Title)
				}
			}
			if !e.Done {
				return
			}
			for _, d := range e.Diffs {
				print("  %s", d.Path)
				for _, l := range diffLines(d.Old, d.New) {
					print("  %c %s", l.op, l.text)
				}
			}
			if e.Failed {
				print("  failed")
			}
			if len(e.Diffs) == 0 {
				lines := split(e.Output)
				for _, l := range lines[:min(len(lines), 20)] {
					print("  %s", l)
				}
				if len(lines) > 20 {
					print("  ... %d more lines", len(lines)-20)
				}
			}
		}
	}
}
