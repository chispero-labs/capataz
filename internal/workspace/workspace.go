// Package workspace gives a worker its own copy of a project, and brings the
// result back as a branch.
//
// The copy is untrusted once a worker has used it. Git runs commands that a
// repository's configuration names, so this package never lets Git read a
// repository that a worker could have changed. It compares the files with a
// separate repository, the store, which workers cannot see.
package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// Workspace is one worker's folder for one project. It is used again for every
// task, because crisol keeps a sandbox, and often a login, for each folder.
type Workspace struct {
	Folder string // the copy that the worker sees
	Repo   string // the user's repository
	Log    string // a file for technical details of the last task
	store  string
	base   string // the commit that the copy was made from
	lock   *os.File
}

// Open finds the repository that contains dir and reserves the worker's folder
// for it, until Close.
func Open(dir, worker string) (*Workspace, error) {
	repo, err := git(dir, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil, err
	}
	if _, err := git(repo, nil, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err != nil {
		return nil, fmt.Errorf("%s has no commits yet; workers start from the last commit", repo)
	}
	state, err := stateDir()
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(repo))
	root := filepath.Join(state, "projects", hex.EncodeToString(sum[:4]), worker)
	w := &Workspace{
		// The last part is the project's name, because crisol ls shows it.
		Folder: filepath.Join(root, "files", filepath.Base(repo)),
		Repo:   repo,
		Log:    filepath.Join(root, "log"),
		store:  filepath.Join(root, "store.git"),
	}
	if err := os.MkdirAll(w.Folder, 0o700); err != nil {
		return nil, err
	}
	// crisol lists folders without symbolic links.
	if w.Folder, err = filepath.EvalSymlinks(w.Folder); err != nil {
		return nil, err
	}
	w.lock, err = os.OpenFile(filepath.Join(root, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(w.lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		w.lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("%s is already working on this project", worker)
		}
		return nil, err
	}
	return w, nil
}

// Close lets another task use the folder.
func (w *Workspace) Close() error { return w.lock.Close() }

// Dirty reports whether the user has changes that the worker will not see.
func (w *Workspace) Dirty() (bool, error) {
	out, err := git(w.Repo, nil, "--no-optional-locks", "status", "--porcelain")
	return out != "", err
}

// Fill replaces the folder's contents with a new clone of a branch, or of the
// last commit if branch is empty. The worker's sandbox must be stopped.
func (w *Workspace) Fill(branch string) error {
	// Keep the folder itself, because the sandbox shares it.
	if err := empty(w.Folder); err != nil {
		return err
	}
	// --no-local copies only what the branch needs, not other branches or
	// deleted commits.
	args := []string{"clone", "--quiet", "--no-local", "--single-branch", "--no-tags"}
	if branch != "" {
		args = append(args, "--branch="+branch)
	}
	if _, err := git(w.Folder, isolated, append(args, w.Repo, ".")...); err != nil {
		return err
	}
	if _, err := git(w.Folder, isolated, "remote", "remove", "origin"); err != nil {
		return err
	}
	var err error
	w.base, err = git(w.Folder, isolated, "rev-parse", "HEAD")
	return err
}

// Changes describes a saved result.
type Changes struct{ Summary, Diff string }

// Save commits the folder's files to a new branch in the user's repository. If
// nothing changed, it makes no branch and returns nil. The worker's sandbox
// must be stopped.
func (w *Workspace) Save(branch, message string) (*Changes, error) {
	// Git would enter these repositories and obey their configuration. Without
	// them, their files are saved like any others.
	if err := removeRepositories(w.Folder); err != nil {
		return nil, err
	}
	if err := w.createStore(); err != nil {
		return nil, err
	}
	store := func(args ...string) (string, error) {
		return git(w.Folder, isolated, append([]string{"--git-dir=" + w.store, "--work-tree=" + w.Folder}, args...)...)
	}
	if _, err := store("read-tree", w.base); err != nil {
		return nil, err
	}
	if _, err := store("add", "--all", "."); err != nil {
		return nil, err
	}
	tree, err := store("write-tree")
	if err != nil {
		return nil, err
	}
	summary, err := store("diff", "--stat=80", "--summary", w.base, tree)
	if err != nil || summary == "" {
		return nil, err
	}
	diff, err := store("diff", w.base, tree)
	if err != nil {
		return nil, err
	}
	name, email := w.config("user.name", "capataz"), w.config("user.email", "capataz@localhost")
	commit, err := git(w.Folder, append([]string{
		"GIT_AUTHOR_NAME=" + name, "GIT_AUTHOR_EMAIL=" + email,
		"GIT_COMMITTER_NAME=" + name, "GIT_COMMITTER_EMAIL=" + email,
	}, isolated...), "--git-dir="+w.store, "commit-tree", tree, "-p", w.base, "-m", message)
	if err != nil {
		return nil, err
	}
	if _, err := store("update-ref", "refs/heads/result", commit); err != nil {
		return nil, err
	}
	_, err = git(w.Repo, nil, "fetch", "--quiet", "--no-tags", "--no-write-fetch-head", "--no-recurse-submodules",
		w.store, "refs/heads/result:refs/heads/"+branch)
	if err != nil {
		return nil, err
	}
	return &Changes{Summary: summary, Diff: diff}, nil
}

// createStore makes an empty repository that borrows the user's objects.
func (w *Workspace) createStore() error {
	if err := os.RemoveAll(w.store); err != nil {
		return err
	}
	format, err := git(w.Repo, nil, "rev-parse", "--show-object-format")
	if err != nil {
		return err
	}
	if _, err := git(w.Repo, isolated, "init", "--quiet", "--bare", "--template=", "--object-format="+format, w.store); err != nil {
		return err
	}
	objects, err := git(w.Repo, nil, "rev-parse", "--path-format=absolute", "--git-path", "objects")
	if err != nil {
		return err
	}
	info := filepath.Join(w.store, "objects", "info")
	if err := os.MkdirAll(info, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(info, "alternates"), []byte(objects+"\n"), 0o600)
}

func (w *Workspace) config(key, fallback string) string {
	if v, err := git(w.Repo, nil, "config", key); err == nil && v != "" {
		return v
	}
	return fallback
}

// removeRepositories deletes .git from dir and every folder inside it. It asks
// the file system for .git in each folder instead of comparing names, because
// macOS also finds .GIT that way.
func removeRepositories(dir string) error {
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		dotGit := filepath.Join(path, ".git")
		if _, err := os.Lstat(dotGit); errors.Is(err, fs.ErrNotExist) {
			return nil
		} else if err != nil {
			return err
		}
		return remove(dotGit)
	})
}

func empty(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := remove(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

// remove also deletes read-only folders, which some tools' caches have.
func remove(path string) error {
	if os.RemoveAll(path) == nil {
		return nil
	}
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if d != nil && d.IsDir() && err == nil {
			_ = os.Chmod(p, 0o700)
		}
		return nil
	})
	return os.RemoveAll(path)
}

func stateDir() (string, error) {
	if d := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "capataz"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "state", "capataz"), nil
}

// isolated makes Git ignore the user's settings, whose filters and hooks could
// run files that a worker changed.
var isolated = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}

func git(dir string, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	for _, e := range os.Environ() {
		// Such as GIT_DIR, which Git sets when it runs capataz from a hook.
		if !strings.HasPrefix(e, "GIT_") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Env = append(cmd.Env, env...)
	// Ctrl-C stops the worker, not Git while it saves the result.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		if msg := strings.TrimSpace(string(exit.Stderr)); msg != "" {
			err = errors.New("git: " + msg)
		} else {
			err = fmt.Errorf("git: %w", err)
		}
	}
	return strings.TrimRight(string(out), "\n"), err
}
