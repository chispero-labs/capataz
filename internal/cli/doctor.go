package cli

import (
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"github.com/chispero-labs/cedalion/internal/crisol"
)

// doctor checks what cedalion needs and says how to fix what is missing.
func doctor(out io.Writer) error {
	failed := false
	check := func(name string, err error) bool {
		if err != nil {
			failed = true
			fmt.Fprintf(out, "FAILED %s: %v\n", name, err)
			return false
		}
		fmt.Fprintln(out, "ok    ", name)
		return true
	}

	check("git", checkGit())
	version, err := crisol.Version()
	if err == nil {
		err = crisol.CheckVersion(version)
	}
	if check(strings.TrimSpace("crisol "+version), err) {
		details, err := crisol.Doctor()
		if !check("crisol doctor", err) && details != "" {
			fmt.Fprintln(out, "       "+strings.ReplaceAll(details, "\n", "\n       "))
		}
	}
	if failed {
		return errors.New("some checks failed")
	}
	return nil
}

func checkGit() error {
	err := exec.Command("git", "version").Run()
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("git is not installed")
	}
	return err
}
