package crisol

import "testing"

func TestCheckVersion(t *testing.T) {
	for v, ok := range map[string]bool{
		"0.1.0":      false,
		"0.0.9":      false,
		"0.1.1":      true,
		"0.1.2":      true,
		"0.1.10":     true,
		"0.2.0-rc.1": true,
		"1.0.0":      true,
		"dev":        true,
	} {
		if err := CheckVersion(v); (err == nil) != ok {
			t.Errorf("CheckVersion(%q) = %v, want ok %v", v, err, ok)
		}
	}
}

func TestRunning(t *testing.T) {
	const list = `AGENT    STATUS    PROJECT         SANDBOX
claude   running   /work/my app    crisol-claude-my-app-1
kiro     stopped   /work/my app    crisol-kiro-my-app-2
claude   running   /work/my app2   crisol-claude-my-app2-3`
	for _, tt := range []struct {
		agent, folder string
		want          bool
	}{
		{"claude", "/work/my app", true},
		{"kiro", "/work/my app", false},
		{"kiro", "/work/my app2", false},
		{"claude", "/work", false},
	} {
		if got := running(list, tt.agent, tt.folder); got != tt.want {
			t.Errorf("running(%s, %s) = %v, want %v", tt.agent, tt.folder, got, tt.want)
		}
	}
}
