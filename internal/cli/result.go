package cli

import (
	"fmt"
	"io"

	"github.com/chispero-labs/chispa/internal/lead"
	"github.com/chispero-labs/chispa/internal/worker"
	"github.com/chispero-labs/chispa/internal/workspace"
)

// apply brings a task's changes into the user's files.
func apply(name string, stdout io.Writer) error {
	branch, err := lead.Branch(".", name)
	if err != nil {
		return err
	}
	summary, err := workspace.Apply(".", branch)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, `%s

The changes of %s are in your files, not committed yet.
Keep them: git commit
Undo:      git merge --abort
`, worker.Clean(summary), branch)
	return nil
}

// discard deletes a task's branch.
func discard(name string, stdout io.Writer) error {
	branch, err := lead.Branch(".", name)
	if err != nil {
		return err
	}
	commit, err := workspace.Discard(".", branch)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Deleted the branch %s.\nTo get it back: git branch %[1]s %s\n", branch, commit)
	return nil
}
