package roster

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	agents := []string{"claude", "mistral"}
	if list, err := Load(agents); err != nil || len(list) != 2 {
		t.Errorf("without files: %v, %v", list, err)
	}
	dir := filepath.Join(config, "chispa", "workers")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"tests.md":      "---\n# mine\ndescription: Writes tests: cheap, use it first.\nworker: mistral\nmodel: \"a/b:7b\"\n---\n\nRun the tests.\n\n---\nTwice.\n",
		"windows.md":    "---\r\nname: docs\r\ndescription: Writes docs\r\nworker: claude\r\n---",
		"notes.txt":     "not a worker",
		"z1.md":         "# No settings",
		"z2.md":         "---\ndescription: x\nworker: claude\n",
		"z3.md":         "---\ndescription: x\nworker: claude\ntools: all\n---\n",
		"z4.md":         "---\ndescription: x\nworker: gemini\n---\n",
		"z5.md":         "---\nname: claude\ndescription: x\nworker: claude\n---\n",
		"z6.md":         "---\nname: tests\ndescription: x\nworker: claude\n---\n",
		"z7.md":         "---\ndescription: >-\n  x\nworker: claude\n---\n",
		"z8.md":         "---\nworker: claude\n---\n",
		"z9.md":         "---\ndescription: x\n---\n",
		"Not a name.md": "---\ndescription: x\nworker: claude\n---\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	list, err := Load(agents)
	want := []Worker{
		{"tests", "mistral", "Writes tests: cheap, use it first.", "a/b:7b", "Run the tests.\n\n---\nTwice."},
		{"docs", "claude", "Writes docs", "", ""},
		{"claude", "claude", "", "", ""},
		{"mistral", "mistral", "", "", ""},
	}
	if len(list) != len(want) {
		t.Fatalf("list = %+v", list)
	}
	for i := range want {
		if list[i] != want[i] {
			t.Errorf("worker %d = %+v, want %+v", i, list[i], want[i])
		}
	}
	problems := err.Error()
	for _, p := range []string{
		"z1.md: the first line must be ---",
		"z2.md: the settings must end with",
		`z3.md: cannot read "tools: all"`,
		`z4.md: unknown worker "gemini"; choose from claude, mistral`,
		"z5.md: claude is already the name of an agent",
		"z6.md: another file already describes tests",
		"z7.md: description needs a value on the same line",
		"z8.md: description is missing",
		"z9.md: worker is missing",
		`Not a name.md: the name "Not a name" may only have`,
	} {
		if !strings.Contains(problems, p) {
			t.Errorf("no %q in:\n%s", p, problems)
		}
	}
	if strings.Count(problems, "\n") != 9 {
		t.Errorf("problems = %s", problems)
	}

	if w, err := Find(agents, "tests"); err != nil || w.Agent != "mistral" {
		t.Errorf("found %+v, %v", w, err)
	}
	if _, err := Find(agents, "z4"); err == nil || !strings.Contains(err.Error(), `unknown worker "z4"; choose from tests, docs, claude, mistral`) ||
		!strings.Contains(err.Error(), "gemini") {
		t.Errorf("err = %v", err)
	}
}
