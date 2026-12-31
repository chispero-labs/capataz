package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Apply merges a result into the user's files, without committing, and returns
// a summary of the changes. If it fails, the user's files are as before.
//
// It is a real merge, because the branch of a later task contains the earlier
// ones. Git could not merge that one after a copy of only the changes.
func Apply(dir, branch string) (summary string, err error) {
	repo, _, err := findResult(dir, branch)
	if err != nil {
		return "", err
	}
	// The merge could not be undone without losing these.
	if changed, err := git(repo, nil, "--no-optional-locks", "status", "--porcelain", "--untracked-files=no"); err != nil {
		return "", err
	} else if changed != "" {
		return "", errors.New("you have uncommitted changes; commit or stash them first")
	}
	ref := "refs/heads/" + branch
	if n, err := git(repo, nil, "rev-list", "--count", "HEAD.."+ref); err != nil {
		return "", err
	} else if n == "0" {
		return "", fmt.Errorf("your current branch already contains %s", branch)
	}
	if err := inTheWay(repo, ref); err != nil {
		return "", err
	}

	// No hooks: core.hooksPath can name a folder in the project, where the
	// worker could have changed them.
	noHooks := func(args ...string) (string, error) {
		return git(repo, nil, append([]string{"-c", "core.hooksPath=" + os.DevNull}, args...)...)
	}
	_, err = noHooks("merge", "--quiet", "--no-ff", "--no-commit", "--no-rerere-autoupdate", branch)
	undo := func(why error) error {
		if _, err := noHooks("merge", "--abort"); err != nil {
			return fmt.Errorf("%w\nThe merge could not be undone: %w", why, err)
		}
		return why
	}
	if err != nil {
		conflicts, listErr := noHooks("diff", "--name-only", "--diff-filter=U")
		if listErr != nil || conflicts == "" { // Git did not begin
			return "", errors.Join(err, listErr)
		}
		return "", undo(fmt.Errorf("your files did not change, because these conflict with %s:\n  %s\nTo solve that yourself: git merge %[1]s",
			branch, strings.ReplaceAll(conflicts, "\n", "\n  ")))
	}
	summary, err = noHooks("diff", "--cached", "--no-color", "--stat=80", "--summary", "HEAD")
	if err != nil {
		return "", undo(err)
	}
	if summary == "" {
		return "", undo(fmt.Errorf("your files already have the changes of %s", branch))
	}
	return summary, nil
}

// Discard deletes a result's branch and returns its last commit, from which the
// user can make the branch again.
func Discard(dir, branch string) (commit string, err error) {
	repo, commit, err := findResult(dir, branch)
	if err != nil {
		return "", err
	}
	_, err = git(repo, nil, "branch", "--quiet", "-D", branch)
	return commit, err
}

// findResult returns the repository that contains dir, and the last commit of a
// branch that chispa made there.
func findResult(dir, branch string) (repo, commit string, err error) {
	if repo, err = git(dir, nil, "rev-parse", "--show-toplevel"); err != nil {
		return "", "", err
	}
	// Unlike rev-parse, this takes only exact names, not such as "x~1".
	commit, err = git(repo, nil, "show-ref", "--verify", "--hash", "refs/heads/"+branch)
	if err != nil || !strings.HasPrefix(branch, "chispa/") {
		return "", "", fmt.Errorf("there is no branch %q from chispa; to list them: git branch --list 'chispa/*'", branch)
	}
	return repo, commit, nil
}

// inTheWay fails if a merge would write over files that are not in the user's
// last commit. Git itself does not protect those that it ignores.
func inTheWay(repo, ref string) error {
	list := func(filter, commits string) ([]string, error) {
		out, err := git(repo, nil, "diff", "--name-only", "--no-renames", "-z", "--diff-filter="+filter, commits)
		return strings.FieldsFunc(out, func(r rune) bool { return r == 0 }), err
	}
	written, err := list("d", "HEAD..."+ref)
	if err != nil {
		return err
	}
	missing, err := list("A", "HEAD.."+ref)
	if err != nil {
		return err
	}
	var found []string
	for _, name := range written {
		if !slices.Contains(missing, name) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(repo, name)); !errors.Is(err, fs.ErrNotExist) {
			found = append(found, fmt.Sprintf("%q", name))
		}
	}
	if found != nil {
		return fmt.Errorf("this would replace files that are not in your last commit; move them first:\n  %s", strings.Join(found, "\n  "))
	}
	return nil
}
