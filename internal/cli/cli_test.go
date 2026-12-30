package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name           string
		args           []string
		code           int
		stdout, stderr string
	}{
		{"no arguments", nil, 0, "Usage:", ""},
		{"help", []string{"help"}, 0, "Usage:", ""},
		{"version", []string{"version"}, 0, "chispa 1.2.3", ""},
		{"unknown", []string{"nope"}, 2, "", `unknown command "nope"`},
		{"extra argument", []string{"workers", "now"}, 2, "", `unexpected argument "now"`},
		{"extra argument for usage", []string{"usage", "claude", "now"}, 2, "", "usage: chispa usage"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if code := Run(tt.args, "1.2.3", &stdout, &stderr); code != tt.code {
				t.Errorf("exit code = %d, want %d", code, tt.code)
			}
			check(t, "stdout", stdout.String(), tt.stdout)
			check(t, "stderr", stderr.String(), tt.stderr)
		})
	}
}

func TestWorkersAndDoctor(t *testing.T) {
	const git = "exit 0"
	tests := []struct {
		name, command  string
		git, crisol    string // shell scripts; empty means not installed
		code           int
		stdout, stderr string
	}{
		{"workers", "workers", git, `[ "$1" = agents ] && printf 'claude\nkiro\n'`, 0, "claude\nkiro\n", ""},
		{"workers without crisol", "workers", git, "", 1, "", "crisol is not installed"},
		{"workers with a broken config", "workers", git, "echo 'crisol: bad config' >&2; exit 1", 1, "", "crisol agents: bad config"},
		{"usage", "usage", git, `[ "$1$2" = usage ] && echo 'claude   week   8% used'`, 0, "8% used", "the first time is slow"},
		{"usage of nothing", "usage", git, "echo 'crisol: there is no x key' >&2; exit 1", 1, "", "crisol usage: there is no x key"},
		{"doctor", "doctor", git, `[ "$1" != version ] || echo crisol 0.2.0`, 0, "ok     crisol 0.2.0\nok     crisol doctor\n", ""},
		{"doctor without git", "doctor", "", "echo crisol 0.2.0", 1, "FAILED git: git is not installed", "some checks failed"},
		{"doctor without crisol", "doctor", git, "", 1, "FAILED crisol: crisol is not installed", "some checks failed"},
		{"doctor with an old crisol", "doctor", git, "echo crisol 0.1.0", 1, "FAILED crisol 0.1.0: chispa needs", "some checks failed"},
		{"doctor when crisol is not ready", "doctor", git,
			`[ "$1" = version ] && echo crisol 0.2.0 && exit; echo "FAILED sbx"; echo "try: sbx login"; exit 1`,
			1, "       FAILED sbx\n       try: sbx login\n", "some checks failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PATH", dir)
			for name, script := range map[string]string{"git": tt.git, "crisol": tt.crisol} {
				if script == "" {
					continue
				}
				if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			var stdout, stderr bytes.Buffer
			if code := Run([]string{tt.command}, "1.2.3", &stdout, &stderr); code != tt.code {
				t.Errorf("exit code = %d, want %d", code, tt.code)
			}
			check(t, "stdout", stdout.String(), tt.stdout)
			check(t, "stderr", stderr.String(), tt.stderr)
		})
	}
}

func check(t *testing.T, stream, got, want string) {
	t.Helper()
	if want == "" && got != "" {
		t.Errorf("%s = %q, want nothing", stream, got)
	}
	if !strings.Contains(got, want) {
		t.Errorf("%s = %q, want it to contain %q", stream, got, want)
	}
}
