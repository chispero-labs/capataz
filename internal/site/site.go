// Package site shows and controls all sandboxes, through sbx and crisol, so
// that the user does not need those tools at hand.
package site

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/chispero-labs/chispa/internal/crisol"
	"github.com/chispero-labs/chispa/internal/worker"
	"github.com/chispero-labs/chispa/internal/workspace"
)

// State is everything on the site.
type State struct {
	Sandboxes []Sandbox
	Approvals []Approval
	SignedIn  []string          // the workers that can start on this project
	Models    map[string]string // what each worker used last, if known
	Keys      []crisol.Key      // API keys kept on this computer
}

// Sandbox is one sbx sandbox.
type Sandbox struct {
	Name, Agent, Status, Folder string
	Crisol                      bool // made by crisol, or by chispa through it
}

// Approval is a blocked connection that the user can allow.
type Approval struct {
	ID, Sandbox, Title, Detail string
	Options                    []Option
	Quiet                      Quiet
	Here                       bool // asked by a sandbox of this project
}

// Quiet says why chispa does not ask about a blocked connection.
type Quiet int

const (
	Ask       Quiet = iota
	Telemetry       // blocked by default
	Silenced        // the user said so
)

// Option is one of the answers that sbx offers.
type Option struct{ ID, Label string }

// Site runs the commands. Workers are crisol's agents, and Dir is a folder in
// the project.
type Site struct {
	Workers []string
	Dir     string
}

// hostLogins are the sbx names of the logins that are kept on the host. The
// others are kept inside each sandbox.
var hostLogins = map[string]string{"claude": "anthropic", "copilot": "copilot"}

// keyed are the providers whose API keys crisol gives to each worker.
var keyed = map[string][]string{
	"kiro":     {"kiro"},
	"lumo":     {"lumo"},
	"mistral":  {"mistral"},
	"opencode": {"anthropic", "google", "groq", "mistral", "openai", "openrouter", "xai"},
}

// harmless is what apt looks up, whenever it runs, about the sandbox's own
// proxy. It leads nowhere else, so there is nothing for the user to decide.
const harmless = "_http._tcp.gateway.docker.internal:443"

// telemetry has the addresses that Claude Code's documentation lists as optional
// telemetry. They stay blocked, and nobody is asked:
// https://code.claude.com/docs/en/network-config
var telemetry = []string{"http-intake.logs.us5.datadoghq.com:443", "browser-intake-us5-datadoghq.com:443"}

// Load lists the sandboxes, the pending approvals and who is signed in. It
// allows the harmless lookup in crisol's sandboxes.
func (s Site) Load() (State, error) {
	out, err := sbx("ls", "--json")
	if err != nil {
		return State{}, err
	}
	var list []struct {
		Name, Agent, Status string
		Workspaces          []string
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return State{}, fmt.Errorf("unexpected output from sbx ls: %w", err)
	}
	var state State
	for _, b := range list {
		box := Sandbox{Name: worker.Clean(b.Name), Agent: worker.Clean(b.Agent), Status: worker.Clean(b.Status)}
		if len(b.Workspaces) > 0 {
			box.Folder = b.Workspaces[0]
		}
		// sbx only knows the kit, which several of crisol's agents share.
		if rest, ok := strings.CutPrefix(b.Name, "crisol-"); ok {
			box.Crisol = true
			best := ""
			for _, w := range s.Workers {
				if strings.HasPrefix(rest, w+"-") && len(w) > len(best) {
					best = w
				}
			}
			if best != "" {
				box.Agent = best
			}
		}
		state.Sandboxes = append(state.Sandboxes, box)
	}
	slices.SortStableFunc(state.Sandboxes, func(a, b Sandbox) int { return rank(a) - rank(b) })
	// The JSON form of this command is not documented, but its table is.
	table, err := sbx("policy", "approval", "ls")
	state.Approvals = slices.DeleteFunc(parseApprovals(table), func(a Approval) bool {
		return a.Title == harmless && strings.HasPrefix(a.Sandbox, "crisol-") &&
			slices.ContainsFunc(a.Options, func(o Option) bool { return o.ID == "allow" }) &&
			s.Answer(a.ID, "allow") == nil
	})
	silenced, silencedErr := workspace.Silenced(s.Dir)
	for i := range state.Approvals {
		switch a := &state.Approvals[i]; {
		case slices.Contains(silenced, a.Title):
			a.Quiet = Silenced
		case slices.Contains(telemetry, a.Title):
			a.Quiet = Telemetry
		}
	}
	err = errors.Join(err, silencedErr, s.loadWorkers(&state))
	slices.SortStableFunc(state.Approvals, func(a, b Approval) int {
		switch {
		case a.Here == b.Here:
			return 0
		case a.Here:
			return -1
		}
		return 1
	})
	return state, err
}

// loadWorkers finds each worker's model, and the workers with a login: on the
// host, as an API key, or in a sandbox where it worked the last time.
func (s Site) loadWorkers(state *State) error {
	out, err := sbx("secret", "ls", "--json")
	if err != nil {
		return err
	}
	var list struct {
		Secrets []struct{ Scope, Name string }
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		return fmt.Errorf("unexpected output from sbx secret ls: %w", err)
	}
	if state.Keys, err = crisol.Keys(); err != nil {
		return err
	}
	state.Models = map[string]string{}
	for _, name := range s.Workers {
		w, err := workspace.Find(s.Dir, name)
		if err != nil {
			return err
		}
		if m := w.Model(); m != "" {
			state.Models[name] = m
		}
		box := ""
		for _, b := range state.Sandboxes {
			if b.Crisol && b.Agent == name && b.Folder == w.Folder {
				box = b.Name
			}
			// The second is a sandbox that crisol or sbx opened in the project itself.
			if b.Folder != "" && (b.Folder == w.Folder || b.Folder == w.Repo) {
				for i := range state.Approvals {
					a := &state.Approvals[i]
					a.Here = a.Here || a.Sandbox == b.Name
				}
			}
		}
		ok := box != "" && w.SignedIn()
		for _, l := range list.Secrets {
			ok = ok || l.Name == hostLogins[name] && (l.Scope == "global" || box != "" && l.Scope == box)
		}
		for _, k := range state.Keys {
			ok = ok || slices.Contains(keyed[name], k.Provider)
		}
		if ok {
			state.SignedIn = append(state.SignedIn, name)
		}
	}
	return nil
}

func rank(b Sandbox) int {
	if b.Status == "running" {
		return 0
	}
	return 1
}

// Stop stops a sandbox and keeps its contents.
func (Site) Stop(name string) error {
	_, err := sbx("stop", name)
	return err
}

// Remove deletes a sandbox, and what is kept only inside it.
func (Site) Remove(name string) error {
	_, err := sbx("rm", "--force", name)
	return err
}

// Answer responds to an approval with one of its options.
func (Site) Answer(id, option string) error {
	_, err := sbx("policy", "approval", "respond", id, "--option", option)
	return err
}

// Silence stops asking about a connection in this project, or asks again. The
// connection stays blocked.
func (s Site) Silence(connection string, yes bool) error {
	return workspace.Silence(s.Dir, connection, yes)
}

// Login returns a command that signs an agent in. It needs the terminal. An
// empty folder means the worker's own folder for the project. After it ends
// well, call done.
func (s Site) Login(agent, folder string) (cmd *exec.Cmd, done func() error, err error) {
	w, err := workspace.Find(s.Dir, agent)
	if err != nil {
		return nil, nil, err
	}
	done = func() error { return nil }
	if folder == "" || folder == w.Folder {
		folder = w.Folder
		done = func() error { return w.SetSignedIn(true) }
	}
	return exec.Command("crisol", "login", agent, folder), done, nil
}

// AddKey returns a command that stores an API key. It needs the terminal.
func (Site) AddKey(k crisol.Key) *exec.Cmd { return crisol.AddKey(k) }

// RemoveKey deletes an API key.
func (Site) RemoveKey(k crisol.Key) error { return crisol.RemoveKey(k) }

// Usage reports what the Claude plan and the API keys have used.
func (Site) Usage() (string, error) {
	out, err := crisol.Usage()
	return worker.Clean(out), err
}

// parseApprovals reads the table from sbx policy approval ls. Its columns start
// below their titles.
func parseApprovals(table string) []Approval {
	lines := strings.Split(table, "\n")
	for len(lines) > 0 && !strings.HasPrefix(lines[0], "APPROVAL ") {
		lines = lines[1:]
	}
	if len(lines) == 0 {
		return nil
	}
	var starts []int
	for _, title := range []string{"APPROVAL", "SANDBOX", "TITLE", "DETAIL", "OPTIONS"} {
		i := strings.Index(lines[0], title)
		if i < 0 {
			return nil
		}
		starts = append(starts, i)
	}
	var out []Approval
	for _, l := range lines[1:] {
		r := []rune(l)
		cell := func(i int) string {
			start, end := min(starts[i], len(r)), len(r)
			if i+1 < len(starts) {
				end = min(starts[i+1], len(r))
			}
			return worker.Clean(strings.TrimSpace(string(r[start:end])))
		}
		a := Approval{ID: cell(0), Sandbox: cell(1), Title: cell(2), Detail: cell(3)}
		for o := range strings.SplitSeq(cell(4), "), ") { // allow (Allow), dismiss (Dismiss)
			id, label, ok := strings.Cut(strings.TrimSuffix(o, ")"), " (")
			if ok && id != "" {
				a.Options = append(a.Options, Option{id, label})
			}
		}
		if a.ID != "" && !strings.ContainsAny(a.ID, " ") && len(a.Options) > 0 {
			out = append(out, a)
		}
	}
	return out
}

func sbx(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "sbx", append([]string{"--no-input"}, args...)...).Output()
	var exit *exec.ExitError
	switch {
	case errors.Is(err, exec.ErrNotFound):
		err = errors.New("sbx is not installed; run: chispa doctor")
	case ctx.Err() != nil:
		err = fmt.Errorf("sbx %s did not answer", args[0])
	case errors.As(err, &exit) && len(exit.Stderr) > 0:
		err = fmt.Errorf("sbx %s: %s", args[0], worker.Clean(strings.TrimSpace(string(exit.Stderr))))
	}
	if !utf8.Valid(out) {
		out = []byte(strings.ToValidUTF8(string(out), "?"))
	}
	return string(out), err
}
