package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/chispero-labs/chispa/internal/task"
	"github.com/chispero-labs/chispa/internal/worker"
	"github.com/chispero-labs/chispa/internal/workspace"
)

// The test binary also plays crisol and chispa, chosen by its name.
func TestMain(m *testing.M) {
	switch filepath.Base(os.Args[0]) {
	case "crisol":
		fakeCrisol(os.Args[1:])
	case "claude-agent-acp":
		dir, err := os.Getwd()
		must(err)
		fakeAgent(dir)
	case "chispa":
		os.Exit(Run(os.Args[1:], "test", os.Stdout, os.Stderr))
	default:
		os.Exit(m.Run())
	}
}

// fakeCrisol keeps the running sandbox's folder in a file, and calls in a log.
func fakeCrisol(args []string) {
	dir := os.Getenv("FAKE_CRISOL")
	running := filepath.Join(dir, "running")
	log, err := os.OpenFile(filepath.Join(dir, "log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	must(err)
	fmt.Fprintln(log, args[0])
	switch args[0] {
	case "agents":
		fmt.Println("claude\nkiro")
	case "ls":
		fmt.Println("AGENT    STATUS    PROJECT   SANDBOX")
		if folder, err := os.ReadFile(running); err == nil {
			fmt.Printf("claude   running   %s   crisol-claude-x\n", folder)
		}
	case "stop":
		if _, err := os.Stat(filepath.Join(dir, "stop-fails")); err == nil {
			fmt.Fprintln(os.Stderr, "crisol: cannot stop")
			os.Exit(1)
		}
		must(os.Remove(running))
	case "acp":
		must(os.WriteFile(running, []byte(args[3]), 0o600))
		fakeAgent(args[3])
	}
}

func fakeAgent(folder string) {
	in := bufio.NewScanner(os.Stdin)
	send := func(format string, a ...any) { fmt.Printf(`{"jsonrpc":"2.0",`+format+"}\n", a...) }
	update := func(json string) {
		send(`"method":"session/update","params":{"sessionId":"s","update":%s}`, json)
	}
	var promptID int
	for in.Scan() {
		var m struct {
			ID     int
			Method string
			Params struct {
				Cwd    string
				Prompt []struct{ Text string }
			}
			Result json.RawMessage
		}
		must(json.Unmarshal(in.Bytes(), &m))
		finish := func(reason string) { send(`"id":%d,"result":{"stopReason":%q}`, promptID, reason) }
		switch m.Method {
		case "initialize":
			send(`"id":%d,"result":{"protocolVersion":1}`, m.ID)
		case "session/new":
			if m.Params.Cwd != folder {
				panic("wrong cwd " + m.Params.Cwd)
			}
			send(`"id":%d,"result":{"sessionId":"s","modes":{"currentModeId":"bypassPermissions","availableModes":[`+
				`{"id":"default","name":"Ask"},{"id":"bypassPermissions","name":"Bypass"}]},"configOptions":[`+
				`{"type":"select","id":"model","name":"Model","currentValue":"b","options":[{"value":"a","name":"Small"},{"value":"b","name":"Big\u001b 5"}]},`+
				`{"type":"select","id":"effort","name":"Effort","currentValue":"m","options":[{"group":"g","name":"G","options":[{"value":"m","name":"Medium"}]}]}]}`, m.ID)
		case "session/set_mode":
			must(os.WriteFile(filepath.Join(os.Getenv("FAKE_CRISOL"), "mode"), in.Bytes(), 0o600))
			send(`"id":%d,"result":{}`, m.ID)
		case "session/set_config_option":
			must(os.WriteFile(filepath.Join(os.Getenv("FAKE_CRISOL"), "model"), in.Bytes(), 0o600))
			send(`"id":%d,"result":{"configOptions":[{"type":"select","id":"model","name":"Model","currentValue":"a","options":[{"value":"a","name":"Small"}]}]}`, m.ID)
		case "session/cancel":
			finish("cancelled")
		case "session/prompt":
			promptID = m.ID
			write := func(name, text string) {
				path := filepath.Join(folder, name)
				must(os.MkdirAll(filepath.Dir(path), 0o755))
				must(os.WriteFile(path, []byte(text), 0o644))
			}
			must(os.WriteFile(filepath.Join(os.Getenv("FAKE_CRISOL"), "prompt"), []byte(m.Params.Prompt[0].Text), 0o600))
			// A follow-up has the new task on its last line.
			prompt := strings.Split(m.Params.Prompt[0].Text, "\n")
			switch prompt[len(prompt)-1] {
			case "write":
				update(`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"Hello \u001b[31mred"}}`)
				// Like Claude's adapter: the command and output come later.
				update(`{"sessionUpdate":"tool_call","toolCallId":"b","title":"Terminal","status":"pending","rawInput":{}}`)
				update(`{"sessionUpdate":"tool_call_update","toolCallId":"b","title":"ls","rawInput":{"command":"ls"}}`)
				update("{\"sessionUpdate\":\"tool_call_update\",\"toolCallId\":\"b\",\"status\":\"completed\"," +
					"\"content\":[{\"type\":\"content\",\"content\":{\"type\":\"text\",\"text\":\"```console\\na.txt\\n```\"}}]}")
				update(`{"sessionUpdate":"usage_update","used":10,"size":100,"cost":{"amount":0.424,"currency":"USD"}}`)
				update(`{"sessionUpdate":"usage_update","used":20,"size":100}`)
				update(fmt.Sprintf(`{"sessionUpdate":"tool_call","toolCallId":"t","title":"Edit %s/new.txt","status":"completed",`+
					`"content":[{"type":"diff","path":"%[1]s/new.txt","oldText":null,"newText":"new\n"}]}`, folder))
				send(`"id":99,"method":"session/request_permission","params":{"sessionId":"s","toolCall":{"toolCallId":"t"},"options":[` +
					`{"optionId":"no","name":"No","kind":"reject_once"},{"optionId":"yes","name":"Yes","kind":"allow_once"}]}`)
			case "hang":
				write("partial.txt", "partial\n")
				write("started", "")
			case "commit":
				write("committed.txt", "one\n")
				runGit(folder, "add", "-A")
				runGit(folder, "commit", "-qm", "by the worker")
				write("uncommitted.txt", "two\n")
				must(os.Remove(filepath.Join(folder, "a.txt")))
				write("ignored.log", "")
				finish("end_turn")
			case "attack":
				evil := "touch " + filepath.Join(os.Getenv("FAKE_CRISOL"), "pwned")
				for _, dir := range []string{"", "nested", "sub/deep"} {
					write(filepath.Join(dir, "file.txt"), "text\n")
					repo := filepath.Join(folder, dir)
					runGit(repo, "init", "-q")
					runGit(repo, "add", "file.txt")
					runGit(repo, "commit", "-qm", "x")
					runGit(repo, "config", "core.fsmonitor", evil)
					runGit(repo, "config", "filter.x.clean", evil)
					write(filepath.Join(dir, ".gitattributes"), "* filter=x\n")
				}
				must(os.Symlink("/etc/passwd", filepath.Join(folder, "link")))
				must(os.MkdirAll(filepath.Join(folder, "cache/read-only"), 0o755))
				write("cache/read-only/f", "")
				must(os.Chmod(filepath.Join(folder, "cache/read-only"), 0o555))
				finish("end_turn")
			case "refuse":
				finish("refusal")
			case "sign in":
				send(`"id":%d,"error":{"code":-32000,"message":"Authentication required"}`, m.ID)
			case "crash":
				fmt.Fprintln(os.Stderr, "crisol: sandbox broke")
				os.Exit(3)
			default:
				finish("end_turn")
			}
		case "": // the answer to the permission request
			if bytes.Contains(m.Result, []byte(`"yes"`)) {
				must(os.WriteFile(filepath.Join(folder, "new.txt"), []byte("new\n"), 0o644))
			}
			finish("end_turn")
		}
	}
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

func runGit(dir string, args ...string) string {
	cmd := exec.Command("git", append([]string{"-c", "user.name=T", "-c", "user.email=t@example.com"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		panic(fmt.Sprintf("git %v: %v\n%s", args, err, out))
	}
	return strings.TrimSpace(string(out))
}

// setup makes a project, changes to it, and installs the fake crisol.
func setup(t *testing.T) (project, fake string) {
	t.Helper()
	bin, fake := t.TempDir(), t.TempDir()
	self, err := os.Executable()
	must(err)
	must(os.Symlink(self, filepath.Join(bin, "crisol")))
	must(os.Symlink(self, filepath.Join(bin, "chispa")))
	// Only these programs, so that a test can never start a real agent, which
	// would use someone's plan.
	for _, name := range []string{"git", "sh", "touch"} {
		path, err := exec.LookPath(name)
		must(err)
		must(os.Symlink(path, filepath.Join(bin, name)))
	}
	t.Setenv("PATH", bin)
	t.Setenv("FAKE_CRISOL", fake)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", filepath.Join(t.TempDir(), "it's state"))
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	// With -race, every process waits a second at exit. Skip that in the fakes.
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	project = filepath.Join(t.TempDir(), "my project")
	must(os.Mkdir(project, 0o755))
	runGit(project, "init", "-q", "-b", "main")
	runGit(project, "config", "user.name", "Owner")
	runGit(project, "config", "user.email", "owner@example.com")
	must(os.WriteFile(filepath.Join(project, "a.txt"), []byte("a\n"), 0o644))
	must(os.WriteFile(filepath.Join(project, ".gitignore"), []byte("*.log\n"), 0o644))
	runGit(project, "add", "-A")
	runGit(project, "commit", "-qm", "first")
	t.Chdir(project)
	return project, fake
}

func chispa(args ...string) (code int, stdout, stderr string) {
	var o, e bytes.Buffer
	code = Run(args, "test", &o, &e)
	return code, o.String(), e.String()
}

func branchIn(t *testing.T, stdout string) string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^Branch: (chispa/\S+)$`).FindStringSubmatch(stdout)
	if m == nil {
		t.Fatalf("no branch in %q", stdout)
	}
	return m[1]
}

func same(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
}

func TestRunTask(t *testing.T) {
	project, fake := setup(t)
	must(os.WriteFile(filepath.Join(project, "a.txt"), []byte("my edit\n"), 0o644))

	code, stdout, stderr := chispa("run", "claude", "write")
	if code != 0 {
		t.Fatalf("exit code %d: %s", code, stderr)
	}
	check(t, "stderr", stderr, "without your uncommitted changes")
	check(t, "stderr", stderr, "Hello [31mred\n> $ ls\n  a.txt\n> Edit new.txt\n  new.txt\n  + new\n")
	b := branchIn(t, stdout)
	same(t, "changes", runGit(project, "diff", "--name-status", "main", b), "A\tnew.txt")
	same(t, "commit", runGit(project, "log", "-1", "--format=%an %ae|%s|%P", b),
		"Owner owner@example.com|write|"+runGit(project, "rev-parse", "main"))
	same(t, "user's state", runGit(project, "status", "--porcelain", "--branch"), "## main\n M a.txt")
	if _, err := os.Stat(filepath.Join(fake, "running")); err == nil {
		t.Error("the sandbox still runs")
	}

	// The next task starts clean, in the same folder.
	_, stdout, _ = chispa("run", "claude", "commit")
	same(t, "changes", runGit(project, "diff", "--name-status", "main", branchIn(t, stdout)),
		"D\ta.txt\nA\tcommitted.txt\nA\tuncommitted.txt")
	same(t, "commits", runGit(project, "rev-list", "--count", "main.."+branchIn(t, stdout)), "1")

	code, stdout, _ = chispa("run", "claude", "nothing")
	if code != 0 || stdout != "No changes.\n" {
		t.Errorf("no changes: exit code %d, stdout %q", code, stdout)
	}
	runGit(project, "fsck", "--strict")

	// A follow-up starts from the earlier result.
	previous := &task.Result{Task: "write", Branch: b}
	result, err := task.Run(t.Context(), task.Request{Dir: ".", Worker: "claude", Task: "commit", Timeout: time.Minute, Previous: previous}, func(any) {})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "parent", runGit(project, "rev-parse", result.Branch+"^"), runGit(project, "rev-parse", b))
}

func TestRunDoesNotObeyTheWorkersGit(t *testing.T) {
	project, fake := setup(t)
	code, stdout, stderr := chispa("run", "claude", "attack")
	if code != 0 {
		t.Fatalf("exit code %d: %s", code, stderr)
	}
	b := branchIn(t, stdout)
	same(t, "nested file", runGit(project, "show", b+":sub/deep/file.txt"), "text")
	same(t, "link", runGit(project, "show", b+":link"), "/etc/passwd")
	// The folder, with its read-only parts, can be used again.
	if code, _, stderr := chispa("run", "claude", "nothing"); code != 0 {
		t.Errorf("exit code %d: %s", code, stderr)
	}
	if _, err := os.Stat(filepath.Join(fake, "pwned")); err == nil {
		t.Error("a command from the worker's Git configuration ran")
	}
}

func TestRunFailures(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		code   int
		stderr string
	}{
		{"no task", []string{"claude"}, 2, "usage: chispa run"},
		{"blank task", []string{"claude", " "}, 2, "usage: chispa run"},
		{"bad timeout", []string{"--timeout", "0s", "claude", "x"}, 2, "usage: chispa run"},
		{"unknown worker", []string{"nope", "x"}, 2, `unknown worker "nope"; choose from claude, kiro`},
		{"unknown mode", []string{"--mode", "yolo", "claude", "x"}, 2, `unknown mode "yolo"; choose from auto, ask, skip`},
		{"nobody to ask", []string{"--mode", "ask", "claude", "x"}, 2, "--mode ask needs the full screen"},
		{"mode without a sandbox", []string{"--no-sandbox", "--mode", "skip", "claude", "x"}, 2, "the mode is always ask"},
		{"refusal", []string{"claude", "refuse"}, 1, "it stopped early (refusal)"},
		{"sign in", []string{"claude", "sign in"}, 1, `the worker is not signed in; run: crisol login claude '`},
		{"crash", []string{"claude", "crash"}, 1, "chispa: the worker stopped: exit status 3\n\nLast messages (all in "},
	}
	setup(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, _, stderr := chispa(append([]string{"run"}, tt.args...)...)
			if code != tt.code {
				t.Errorf("exit code = %d, want %d", code, tt.code)
			}
			check(t, "stderr", stderr, tt.stderr)
		})
	}
}

func TestRunRemembersTheLogin(t *testing.T) {
	project, _ := setup(t)
	for _, tt := range []struct {
		task string
		want bool
	}{{"write", true}, {"crash", true}, {"sign in", false}, {"crash", false}} {
		chispa("run", "claude", tt.task)
		w, err := workspace.Find(project, "claude")
		must(err)
		if got := w.SignedIn(); got != tt.want {
			t.Errorf("after %q, signed in = %v", tt.task, got)
		}
		same(t, "model", w.Model(), "Big 5, medium effort")
	}
}

// hire writes a worker file.
func hire(name, text string) {
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "chispa", "workers")
	must(os.MkdirAll(dir, 0o700))
	must(os.WriteFile(filepath.Join(dir, name+".md"), []byte(text), 0o600))
}

func TestRunWithAWorkerFile(t *testing.T) {
	project, fake := setup(t)
	hire("tests", "---\ndescription: Writes tests\nworker: claude\nmodel: small\n---\nBe brief.\n")
	hire("costly", "---\ndescription: Thinks\nworker: claude\nmodel: b\n---\n")
	hire("typo", "---\ndescription: Thinks\nworker: claude\nmodel: smal\n---\n")
	read := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(fake, name))
		_ = os.Remove(filepath.Join(fake, name))
		return string(b)
	}

	_, stdout, _ := chispa("workers")
	same(t, "workers", stdout, "costly (claude, b): Thinks\ntests (claude, small): Writes tests\ntypo (claude, smal): Thinks\nclaude\nkiro\n")

	code, stdout, stderr := chispa("run", "tests", "write")
	if code != 0 {
		t.Fatalf("exit code %d: %s", code, stderr)
	}
	check(t, "model", read("model"), `"value":"a"`)
	same(t, "prompt", read("prompt"), "Instructions for all your work here:\n\nBe brief.\n\nYour task:\n\nwrite")
	same(t, "commit", runGit(project, "log", "-1", "--format=%s", branchIn(t, stdout)), "write")
	w, err := workspace.Find(project, "claude")
	must(err)
	same(t, "remembered model", w.Model(), "Small")

	if code, _, stderr := chispa("run", "costly", "write"); code != 0 {
		t.Fatalf("exit code %d: %s", code, stderr)
	}
	same(t, "a model that is set already", read("model"), "")
	same(t, "prompt without instructions", read("prompt"), "write")

	code, _, stderr = chispa("run", "typo", "write")
	if code != 1 || read("prompt") != "" {
		t.Errorf("a wrong model: exit code %d, and it may have worked", code)
	}
	check(t, "stderr", stderr, `it has no model "smal"; it offers a, b`)

	hire("broken", "nothing")
	code, stdout, stderr = chispa("workers")
	if code != 1 {
		t.Errorf("exit code = %d", code)
	}
	check(t, "stdout", stdout, "tests (claude, small)")
	check(t, "stderr", stderr, "broken.md: the first line must be ---")
	if code, _, _ := chispa("run", "claude", "nothing"); code != 0 {
		t.Error("a broken file stops other workers")
	}
}

func TestRunModeAndSpend(t *testing.T) {
	project, fake := setup(t)
	sent := func() string {
		b, _ := os.ReadFile(filepath.Join(fake, "mode"))
		_ = os.Remove(filepath.Join(fake, "mode"))
		return regexp.MustCompile(`"modeId":"\w*"`).FindString(string(b))
	}
	code, _, stderr := chispa("run", "claude", "write")
	if code != 0 {
		t.Fatalf("exit code %d: %s", code, stderr)
	}
	check(t, "stderr", stderr, "chispa: this task used about $0.42 at API prices\n")
	same(t, "mode by default", sent(), "")
	_, _, stderr = chispa("run", "--mode", "auto", "claude", "write") // not offered
	check(t, "stderr", stderr, "does not offer the auto mode")
	same(t, "mode that is not offered", sent(), "")
	_, _, stderr = chispa("run", "--mode", "skip", "claude", "nothing")
	if strings.Contains(stderr, "used") {
		t.Errorf("a cost that nobody reported: %s", stderr)
	}
	same(t, "mode that is set already", sent(), "")

	for answer, want := range map[string]string{"yes": "new", "": ""} {
		var modes []worker.Mode
		r := task.Request{Dir: ".", Worker: "claude", Task: "write", Timeout: time.Minute, Mode: worker.Ask,
			Ask: func(context.Context, worker.Question) string { return answer }}
		result, err := task.Run(t.Context(), r, func(e any) {
			if m, ok := e.(worker.Mode); ok {
				modes = append(modes, m)
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		same(t, "ask", sent(), `"modeId":"default"`)
		same(t, "modes", fmt.Sprint(modes), "[ask]")
		if got := result.Branch != ""; got != (want != "") {
			t.Errorf("answer %q: changes = %v", answer, got)
		} else if got {
			same(t, "file", runGit(project, "show", result.Branch+":new.txt"), want)
		}
	}
}

func TestRunWithoutASandbox(t *testing.T) {
	project, fake := setup(t)
	bin := os.Getenv("PATH")
	must(os.Remove(filepath.Join(bin, "crisol"))) // not needed

	code, _, stderr := chispa("run", "--no-sandbox", "claude", "write")
	if code != 1 {
		t.Errorf("exit code = %d", code)
	}
	check(t, "stderr", stderr, "npm install -g @agentclientprotocol/claude-agent-acp")

	self, err := os.Executable()
	must(err)
	must(os.Symlink(self, filepath.Join(bin, "claude-agent-acp")))
	code, stdout, stderr := chispa("run", "--no-sandbox", "claude", "write")
	if code != 0 || stdout != "No changes.\n" {
		t.Errorf("a refused action: exit code %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	check(t, "stderr", stderr, "use your logins")
	if mode, _ := os.ReadFile(filepath.Join(fake, "mode")); !bytes.Contains(mode, []byte(`"modeId":"default"`)) {
		t.Errorf("the agent was not told to ask: %s", mode)
	}

	var asked worker.Question
	r := task.Request{Dir: ".", Worker: "claude", Task: "write", Timeout: time.Minute, NoSandbox: true,
		Ask: func(_ context.Context, q worker.Question) string { asked = q; return "yes" }}
	result, err := task.Run(t.Context(), r, func(any) {})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "file", runGit(project, "show", result.Branch+":new.txt"), "new")
	same(t, "question", asked.Tool.Title+" "+fmt.Sprint(asked.Options), "Edit new.txt [{no No} {yes Yes}]")
}

func TestRunOutsideARepository(t *testing.T) {
	setup(t)
	t.Chdir(t.TempDir())
	code, _, stderr := chispa("run", "claude", "write")
	if code != 1 {
		t.Errorf("exit code = %d", code)
	}
	check(t, "stderr", stderr, "not a git repository")
	runGit(".", "init", "-q")
	_, _, stderr = chispa("run", "claude", "write")
	check(t, "stderr", stderr, "has no commits yet")
}

func TestRunRescuesUnsavedWork(t *testing.T) {
	project, fake := setup(t)
	// Kill chispa while the worker works.
	cmd := exec.Command("chispa", "run", "claude", "hang")
	must(cmd.Start())
	folder := waitForWorker(t, fake, cmd)
	must(cmd.Process.Kill())
	_ = cmd.Wait()

	code, _, stderr := chispa("run", "claude", "nothing")
	if code != 0 {
		t.Fatalf("exit code %d: %s", code, stderr)
	}
	m := regexp.MustCompile(`chispa/recovered-hang-\w+`).FindString(stderr)
	if m == "" {
		t.Fatalf("no recovered branch in %q", stderr)
	}
	same(t, "file", runGit(project, "show", m+":partial.txt"), "partial")

	// The next task has nothing to rescue.
	_, _, stderr = chispa("run", "claude", "commit")
	if strings.Contains(stderr, "earlier task") {
		t.Errorf("rescued again: %s", stderr)
	}
	check(t, "stderr", stderr, "Not saved, because Git ignores them: ignored.log.")

	// Files without a record are moved, not deleted.
	must(os.Remove(filepath.Join(folder, "../../task.json")))
	_, _, stderr = chispa("run", "claude", "nothing")
	dir := regexp.MustCompile(`They are now in (.*)\.\n`).FindStringSubmatch(stderr)
	if dir == nil {
		t.Fatalf("not set aside: %q", stderr)
	}
	if _, err := os.Stat(filepath.Join(dir[1], "committed.txt")); err != nil {
		t.Error(err)
	}
}

// waitForWorker returns the folder in which the "hang" task has started.
func waitForWorker(t *testing.T, fake string, cmd *exec.Cmd) string {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if folder, err := os.ReadFile(filepath.Join(fake, "running")); err == nil {
			if _, err := os.Stat(filepath.Join(string(folder), "started")); err == nil {
				return string(folder)
			}
		}
	}
	_ = cmd.Process.Kill()
	t.Fatal("the worker did not start")
	return ""
}

func TestRunKeepsTheResultWhenTheSandboxDoesNotStop(t *testing.T) {
	project, fake := setup(t)
	must(os.WriteFile(filepath.Join(fake, "stop-fails"), nil, 0o600))
	code, stdout, stderr := chispa("run", "claude", "write")
	if code != 1 || stdout != "" {
		t.Errorf("exit code = %d, stdout = %q", code, stdout)
	}
	check(t, "stderr", stderr, "the result is not saved, only in ")
	same(t, "branches", runGit(project, "branch", "--list", "chispa/*"), "")
}

func TestRunSavesPartialWork(t *testing.T) {
	project, _ := setup(t)
	code, stdout, stderr := chispa("run", "--timeout", "2s", "claude", "hang")
	if code != 1 {
		t.Errorf("exit code = %d", code)
	}
	check(t, "stderr", stderr, "chispa: stopped after 2s")
	same(t, "file", runGit(project, "show", branchIn(t, stdout)+":partial.txt"), "partial")
}

func TestRunInterrupt(t *testing.T) {
	project, fake := setup(t)
	var stdout, stderr bytes.Buffer
	cmd := exec.Command("chispa", "run", "claude", "hang")
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	must(cmd.Start())
	waitForWorker(t, fake, cmd)
	// Meanwhile, the same worker cannot take another task here.
	_, _, busy := chispa("run", "claude", "write")
	check(t, "stderr", busy, "claude is already working on this project")
	must(cmd.Process.Signal(syscall.SIGINT))
	if err := cmd.Wait(); cmd.ProcessState.ExitCode() != 1 {
		t.Errorf("err = %v", err)
	}
	check(t, "stderr", stderr.String(), "chispa: interrupted")
	same(t, "file", runGit(project, "show", branchIn(t, stdout.String())+":partial.txt"), "partial")
}
