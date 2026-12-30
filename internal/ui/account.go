package ui

import (
	"maps"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chispero-labs/chispa/internal/crisol"
	"github.com/chispero-labs/chispa/internal/worker"
)

// usageMsg is crisol's report. Both can be set, if only a part failed.
type usageMsg struct {
	report string
	err    error
}

var modeHints = map[worker.Mode]string{
	"":          "as in crisol's configuration",
	worker.Auto: "the worker checks its actions itself",
	worker.Ask:  "you answer each question",
	worker.Skip: "no questions; the sandbox is the only limit",
}

func (m *model) chooseMode(name string) tea.Cmd {
	if m.request.NoSandbox {
		m.say("Without a sandbox, workers always ask. Type /sandbox to go back.")
		return nil
	}
	set := func(mode worker.Mode) {
		m.request.Mode, m.mode = mode, mode
		if mode == "" {
			m.say(green.Render("✓ ") + "Workers use their own mode.")
			return
		}
		m.say(green.Render("✓ ") + "The next tasks use the " + string(mode) + " mode: " + modeHints[mode] + ".")
	}
	if name != "" {
		mode := worker.Mode(strings.ToLower(name))
		if !slices.Contains(worker.Modes, mode) {
			m.say("I don't know the mode " + worker.Clean(name) + ". Choose auto, ask or skip.")
			return nil
		}
		set(mode)
		return nil
	}
	d := &dialog{title: "When should workers ask for permission?",
		text: "Only Claude has all of these modes. In ask, the others decide themselves what to ask. Waiting for your answer counts towards the time limit."}
	for i, mode := range append([]worker.Mode{""}, worker.Modes...) {
		label, hint := string(mode), modeHints[mode]
		if mode == "" {
			label = "default"
		}
		if mode == m.request.Mode {
			d.row = i
			hint += ", chosen now"
		}
		d.choices = append(d.choices, choice{label, label, hint, func() tea.Cmd {
			m.closeDialog(d)
			set(mode)
			m.refresh()
			return nil
		}})
	}
	m.open(d)
	return nil
}

const keysUsage = "To add a key, type /keys add <provider> [name], such as /keys add mistral work."

// keys lists the API keys. With "add mistral work", it adds one.
func (m *model) keys(arg string) tea.Cmd {
	if words := strings.Fields(arg); len(words) > 0 {
		if words[0] != "add" || len(words) < 2 || len(words) > 3 || !slices.Contains(crisol.Providers, words[1]) {
			m.say(keysUsage + " The providers are " + strings.Join(crisol.Providers, ", ") + ".")
			return nil
		}
		k := crisol.Key{Provider: words[1], Name: crisol.DefaultKey}
		if len(words) == 3 {
			k.Name = words[2]
		}
		return m.addKey(k)
	}
	m.open(&dialog{title: "API keys", live: func() (string, []choice) {
		var out []choice
		count := map[string]int{}
		for _, k := range m.site.Keys {
			count[k.Provider]++
		}
		for _, k := range m.site.Keys {
			hint := ""
			if count[k.Provider] > 1 {
				hint = "one of " + plural(count[k.Provider], "key")
			}
			out = append(out, choice{k.Provider + "/" + k.Name, k.Provider + "/" + k.Name, hint, func() tea.Cmd {
				m.open(m.deleteKey(k))
				return nil
			}})
		}
		text := m.listText(len(out), "None yet. Workers can also sign in without one: /login.")
		if m.siteKnown && m.siteErr == nil {
			if len(out) > 0 {
				text = "Kept on this computer; workers only see a placeholder. With several for a provider, choose one in crisol's configuration, ~/.config/crisol/config.toml."
			}
			out = append(out, choice{"+", "Add a key…", "", func() tea.Cmd {
				m.open(m.newKey())
				return nil
			}})
		}
		return text, out
	}})
	return m.load()
}

// newKey asks for the provider of a key. It never replaces a key, because the
// user has not named one.
func (m *model) newKey() *dialog {
	d := &dialog{title: "A key for which provider?"}
	for _, p := range crisol.Providers {
		k := crisol.Key{Provider: p, Name: crisol.DefaultKey}
		hint, pick := "", func() tea.Cmd {
			m.dialogs = nil
			return m.addKey(k)
		}
		if slices.Contains(m.site.Keys, k) {
			hint = "to add another, type /keys add " + p + " <name>"
			pick = nil
		}
		d.choices = append(d.choices, choice{p, p, hint, pick})
	}
	return d
}

func (m *model) addKey(k crisol.Key) tea.Cmd {
	return tea.ExecProcess(m.opts.Site.AddKey(k), func(err error) tea.Msg {
		return actedMsg{done: "Stored the key " + k.Provider + "/" + k.Name, err: err}
	})
}

func (m *model) deleteKey(k crisol.Key) *dialog {
	name := k.Provider + "/" + k.Name
	d := &dialog{title: "Delete the key " + name + "?", danger: true,
		text: "It is deleted from this computer, for all projects. It stays valid at the provider until you revoke it there."}
	d.choices = []choice{
		{"no", "No, keep it", "", func() tea.Cmd { m.closeDialog(d); return nil }},
		{"yes", "Yes, delete it", "", func() tea.Cmd {
			m.closeDialog(d)
			return m.act("Deleted the key "+name, func() error { return m.opts.Site.RemoveKey(k) })
		}},
	}
	return d
}

// usage shows what the tasks here have used, and asks the providers for the
// rest.
func (m *model) usage() tea.Cmd {
	if m.asking {
		m.say(dim.Render("Still asking the providers."))
		return nil
	}
	var out []string
	for _, key := range slices.Sorted(maps.Keys(m.spent)) {
		name, _, _ := strings.Cut(key, " ")
		out = append(out, "  "+pad(name, 10)+" "+m.spent[key].String())
	}
	if len(out) > 0 {
		m.say(bold.Render("Tasks since you opened chispa") + "\n" + strings.Join(out, "\n") + "\n" +
			dim.Render("The workers' own estimates. If a plan covers a worker, this is not billed."))
	}
	m.asking = true
	m.begin()
	m.say(dim.Render("Asking the providers about your plan and API keys. The first time is slow."))
	return func() tea.Msg {
		report, err := m.opts.Site.Usage()
		return usageMsg{report, err}
	}
}

func (m *model) showUsage(msg usageMsg) {
	m.asking = false
	m.end(msg.err)
	if msg.report != "" {
		m.say(bold.Render("Plan and API keys") + "\n" + tabs(worker.Clean(msg.report)))
	}
	if msg.err != nil {
		m.fail(msg.err)
	}
	m.refresh()
}
