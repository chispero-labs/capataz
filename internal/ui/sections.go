package ui

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chispero-labs/chispa/internal/site"
	"github.com/chispero-labs/chispa/internal/task"
	"github.com/chispero-labs/chispa/internal/worker"
)

// Controller lists and changes sandboxes. It is site.Site, except in tests.
type Controller interface {
	Load() (site.State, error)
	Stop(name string) error
	Remove(name string) error
	Answer(id, option string) error
	Silence(connection string, yes bool) error
	Login(agent, folder string) (cmd *exec.Cmd, done func() error, err error)
}

type (
	siteMsg struct {
		state site.State
		err   error
	}
	// actedMsg is the end of something the user asked for.
	actedMsg struct {
		done string
		err  error
	}
)

// command is something the user can type.
type command struct {
	name, hint string
	busy       bool // also while a worker works
	run        func(m *model, arg string) tea.Cmd
}

func commands() []command {
	return []command{
		{"/connections", "allow or refuse blocked connections", true, func(m *model, _ string) tea.Cmd { return m.connections() }},
		{"/sandboxes", "stop, delete or sign in to sandboxes", true, func(m *model, _ string) tea.Cmd { return m.sandboxes() }},
		{"/worker", "choose who does the next task", false, (*model).chooseWorker},
		{"/new", "start the next task from your last commit", false, func(m *model, _ string) tea.Cmd {
			m.request.Previous = nil
			m.say(dim.Render("The next task starts from your last commit."))
			return nil
		}},
		{"/details", "show all output and changes, or only the first lines", true, func(m *model, _ string) tea.Cmd {
			m.all = !m.all
			m.redraw()
			return nil
		}},
		{"/login", "sign the worker in", false, func(m *model, _ string) tea.Cmd { return m.loginWorker() }},
		{"/stop", "stop the worker and save what it has done (or press esc)", true, func(m *model, _ string) tea.Cmd {
			m.stopWorker()
			return nil
		}},
		{"/nosandbox", "run workers directly on this computer: dangerous", false, func(m *model, _ string) tea.Cmd {
			if !m.request.NoSandbox {
				m.request.Task = ""
				m.warn()
			}
			return nil
		}},
		{"/sandbox", "run workers in sandboxes again", false, func(m *model, _ string) tea.Cmd {
			m.request.NoSandbox = false
			m.preferSignedIn()
			m.say(green.Render("✓ ") + "Workers run in sandboxes.")
			return nil
		}},
		{"/help", "list the commands", true, func(m *model, _ string) tea.Cmd {
			var out []string
			for _, c := range commands() {
				out = append(out, yellow.Render(pad(c.name, 14))+c.hint)
			}
			m.say(strings.Join(out, "\n") + "\n\n" + dim.Render("shift+enter adds a line · ↑↓ and page up, page down scroll"))
			return nil
		}},
		{"/quit", "close chispa", false, func(*model, string) tea.Cmd { return tea.Quit }},
	}
}

// matches lists the commands that fit what the user has typed so far.
func (m *model) matches() []command {
	text := m.input.Value()
	if !strings.HasPrefix(text, "/") || strings.ContainsAny(text, " \n") {
		return nil
	}
	var first, other []command
	for _, c := range commands() {
		if strings.HasPrefix(c.name, text) {
			first = append(first, c)
		} else if strings.Contains(c.name, text[1:]) {
			other = append(other, c)
		}
	}
	return append(first, other...)
}

func (m *model) command(text string) tea.Cmd {
	name, arg, _ := strings.Cut(text, " ")
	for _, c := range commands() {
		if c.name != name {
			continue
		}
		if m.running && !c.busy {
			m.say(yellow.Render("! ") + name + " has to wait until the task ends. /stop ends it now.")
			return nil
		}
		return c.run(m, strings.TrimSpace(arg))
	}
	m.say("I don't know " + worker.Clean(name) + ". Type / to see what I can do.")
	return nil
}

// menuView shows the commands that match, above the input.
func (m *model) menuView(width, height int) string {
	list := m.matches()
	var out []string
	from, to := window(len(list), m.menu, max(1, height))
	for i := from; i < to; i++ {
		name := pad(list[i].name, 14)
		if i == m.menu {
			name = yellow.Bold(true).Render("❯ " + name)
		} else {
			name = "  " + name
		}
		out = append(out, cut(" "+name+dim.Render(list[i].hint), width))
	}
	return strings.Join(out, "\n")
}

func (m *model) load() tea.Cmd {
	if m.loading || m.opts.Site == nil {
		return nil
	}
	m.loading = true
	return func() tea.Msg {
		s, err := m.opts.Site.Load()
		return siteMsg{s, err}
	}
}

// loaded shows the new state, and asks about a connection that the current
// worker needs, once.
func (m *model) loaded(msg siteMsg) {
	m.loading, m.siteErr, m.siteKnown = false, msg.err, true
	if msg.err == nil || len(msg.state.Sandboxes) > 0 {
		m.site = msg.state
		m.preferSignedIn()
	}
	m.reload()
	if !m.running || m.request.NoSandbox || m.dialog() != nil || m.input.Value() != "" {
		return
	}
	for _, b := range m.site.Sandboxes {
		if b.Folder == "" || b.Folder != m.folder {
			continue
		}
		for _, a := range m.site.Approvals {
			if a.Sandbox == b.Name && a.Quiet == site.Ask && !m.seen[a.ID] {
				m.seen[a.ID] = true
				m.interrupt(m.connection(a))
				m.feel(asking)
				return
			}
		}
	}
}

// connections is the list of blocked connections.
func (m *model) connections() tea.Cmd {
	m.open(&dialog{title: "Blocked connections", live: func() (string, []choice) {
		var out []choice
		for _, a := range m.site.Approvals {
			hint := "asked by " + a.Sandbox
			switch a.Quiet {
			case site.Telemetry:
				hint = "telemetry, blocked by default"
			case site.Silenced:
				hint = "blocked; you chose not to be asked"
			}
			out = append(out, choice{a.ID, a.Title, hint, func() tea.Cmd {
				m.open(m.connection(a))
				return nil
			}})
		}
		return m.listText(len(out), "Nothing is blocked. When a sandbox tries to reach a new address, it waits here for you."), out
	}})
	return m.load()
}

// connection asks what to do with one blocked connection.
func (m *model) connection(a site.Approval) *dialog {
	d := &dialog{title: "Allow a connection to " + a.Title + "?"}
	d.text = "Asked by " + a.Sandbox + ".\n" + a.Detail + "\n\nAllowing it applies to this sandbox and address only. Whatever the worker " +
		"can read, it can also send there."
	for _, o := range a.Options {
		hint := ""
		switch o.ID {
		case "allow":
			hint = "the worker can use it on its next try"
		case "dismiss":
			hint = "stays blocked; sbx asks again if it is needed again"
		}
		d.choices = append(d.choices, choice{o.ID, o.Label, hint, func() tea.Cmd {
			m.closeDialog(d)
			m.calm()
			return m.act(o.Label+": "+a.Title, func() error { return m.opts.Site.Answer(a.ID, o.ID) })
		}})
	}
	silence := func(yes bool, done string) func() tea.Cmd {
		return func() tea.Cmd {
			m.closeDialog(d)
			m.calm()
			return m.act(done+a.Title, func() error { return m.opts.Site.Silence(a.Title, yes) })
		}
	}
	switch a.Quiet {
	case site.Ask:
		d.choices = append(d.choices, choice{"never", "Do not ask again", "stays blocked, in this project", silence(true, "Blocked, and chispa will not ask again: ")})
	case site.Silenced:
		d.choices = append(d.choices, choice{"ask", "Ask me again", "stays blocked until you allow it", silence(false, "chispa will ask again about: ")})
	}
	d.choices = append(d.choices, choice{"later", "Decide later", "it stays in /connections", func() tea.Cmd {
		m.closeDialog(d)
		m.calm()
		return nil
	}})
	d.cancel = func() tea.Cmd { m.calm(); return nil }
	return d
}

func (m *model) sandboxes() tea.Cmd {
	m.open(&dialog{title: "Sandboxes", live: func() (string, []choice) {
		var out []choice
		for _, b := range m.site.Sandboxes {
			status := "○ " + b.Status
			if b.Status == "running" {
				status = "● " + b.Status
			}
			out = append(out, choice{b.Name, pad(b.Agent, 10) + " " + status, short(b.Folder), func() tea.Cmd {
				m.open(m.sandbox(b))
				return nil
			}})
		}
		return m.listText(len(out), "None yet. A worker's first task creates one."), out
	}})
	return m.load()
}

func (m *model) listText(n int, none string) string {
	switch {
	case m.siteErr != nil:
		return red.Render("✗ " + oneLine(m.siteErr.Error()))
	case !m.siteKnown:
		return "Loading…"
	case n == 0:
		return none
	}
	return ""
}

// sandbox offers what can be done with one sandbox.
func (m *model) sandbox(b site.Sandbox) *dialog {
	d := &dialog{title: b.Name, text: b.Agent + ", " + b.Status + "\n" + worker.Clean(b.Folder)}
	back := func() tea.Cmd { m.closeDialog(d); return nil }
	if m.running && !m.request.NoSandbox && b.Folder != "" && b.Folder == m.folder {
		d.text += "\n\nA worker is using it now. Type /stop to end the task first."
		d.choices = []choice{{"back", "Back", "", back}}
		return d
	}
	if b.Status == "running" {
		d.choices = append(d.choices, choice{"stop", "Stop", "keeps its contents", func() tea.Cmd {
			m.closeDialog(d)
			return m.act("Stopped "+b.Name, func() error { return m.opts.Site.Stop(b.Name) })
		}})
	}
	if b.Crisol && !m.running {
		d.choices = append(d.choices, choice{"login", "Sign in", "opens the login of " + b.Agent, func() tea.Cmd {
			m.closeDialog(d)
			return m.login(b.Agent, b.Folder)
		}})
	}
	d.choices = append(d.choices, choice{"delete", "Delete…", "", func() tea.Cmd {
		sure := &dialog{title: "Delete " + b.Name + "?", danger: true,
			text: "Conversations, installed tools and logins kept only inside are lost. Project folders are not touched."}
		sure.choices = []choice{
			{"no", "No, keep it", "", func() tea.Cmd { m.closeDialog(sure); return nil }},
			{"yes", "Yes, delete it", "", func() tea.Cmd {
				m.closeDialog(sure)
				m.closeDialog(d)
				return m.act("Deleted "+b.Name, func() error { return m.opts.Site.Remove(b.Name) })
			}},
		}
		m.open(sure)
		return nil
	}}, choice{"back", "Back", "", back})
	return d
}

func (m *model) act(done string, f func() error) tea.Cmd {
	return func() tea.Msg { return actedMsg{done, f()} }
}

// login signs an agent in. An empty folder means its folder for this project.
func (m *model) login(agent, folder string) tea.Cmd {
	cmd, done, err := m.opts.Site.Login(agent, folder)
	if err != nil {
		m.fail(err)
		return nil
	}
	return tea.ExecProcess(cmd, func(err error) tea.Msg {
		if err == nil {
			err = done()
		}
		return actedMsg{"Login finished: " + agent, err}
	})
}

func (m *model) loginWorker() tea.Cmd {
	if m.request.NoSandbox {
		m.say("Without a sandbox, the worker uses the login on this computer. Open " + m.request.Worker + " yourself to sign in.")
		return nil
	}
	return m.login(m.request.Worker, "")
}

// workers lists who can start now, and who needs a login first. Without a
// sandbox, it is who is installed on this computer; their logins are unknown.
func (m *model) workers() (ready, others []string) {
	if m.request.NoSandbox {
		return m.opts.Installed(), nil
	}
	for _, w := range m.opts.Workers {
		if slices.Contains(m.site.SignedIn, w) {
			ready = append(ready, w)
		} else {
			others = append(others, w)
		}
	}
	return ready, others
}

// preferSignedIn picks a worker that can start, unless the user chose one.
func (m *model) preferSignedIn() {
	ready, _ := m.workers()
	if !m.chosen && !m.running && len(ready) > 0 && !slices.Contains(ready, m.request.Worker) {
		m.request.Worker = ready[0]
	}
}

func (m *model) choose(name string) {
	m.request.Worker, m.chosen = name, true
	m.say(green.Render("✓ ") + name + " does the next task.")
}

func (m *model) chooseWorker(name string) tea.Cmd {
	ready, others := m.workers()
	switch {
	case slices.Contains(ready, name):
		m.choose(name)
		return nil
	case slices.Contains(others, name):
		m.choose(name)
		if m.siteKnown && m.siteErr == nil {
			m.say(yellow.Render("! ") + name + " does not seem to be signed in. Type " + bold.Render("/login") + ".")
		}
		return nil
	case name != "":
		m.say(worker.Clean(name) + " is not available. Type /worker to see who is.")
		return nil
	}
	d := &dialog{title: "Who does the next task?"}
	d.live = func() (string, []choice) {
		ready, others := m.workers()
		var out []choice
		for _, w := range ready {
			hint := "signed in"
			if m.request.NoSandbox {
				hint = "installed"
			}
			if w == m.request.Worker {
				hint += ", chosen now"
			}
			out = append(out, choice{w, w, hint, func() tea.Cmd {
				m.closeDialog(d)
				m.choose(w)
				m.refresh()
				return nil
			}})
		}
		if len(others) > 0 && m.siteKnown {
			out = append(out, choice{"+", "Sign in to another…", strings.Join(others, ", "), func() tea.Cmd {
				m.open(m.signIn(d))
				return nil
			}})
		}
		if m.request.NoSandbox {
			if len(ready) == 0 {
				return "None of the workers is installed on this computer.", out
			}
			return "", out
		}
		return m.listText(len(ready), "Nobody is signed in yet."), out
	}
	m.open(d)
	d.row = max(0, slices.Index(ready, m.request.Worker))
	return m.load()
}

// signIn lists the workers without a known login, on top of the list parent.
func (m *model) signIn(parent *dialog) *dialog {
	d := &dialog{title: "Sign in to which worker?",
		text: "Claude's login works in all projects. The others need one for each project."}
	_, others := m.workers()
	for _, w := range others {
		d.choices = append(d.choices, choice{w, w, "", func() tea.Cmd {
			m.closeDialog(d)
			m.closeDialog(parent)
			m.request.Worker, m.chosen = w, true
			return m.login(w, "")
		}})
	}
	return d
}

// warn explains the risks and waits for the user to accept them.
func (m *model) warn() {
	m.say(red.Render("⚠ ") + task.Risks)
	m.feel(asking)
	d := &dialog{title: "Run workers without a sandbox?", text: "Read the risks above first.", danger: true}
	no := func() tea.Cmd {
		m.closeDialog(d)
		m.feel(idle)
		m.say(green.Render("✓ ") + "Good. Workers run in sandboxes.")
		m.refresh()
		return nil
	}
	d.cancel = no
	d.choices = []choice{
		{"no", "No, keep the sandbox", "recommended", no},
		{"yes", "Yes, I accept the risks", "", func() tea.Cmd {
			m.closeDialog(d)
			m.feel(idle)
			m.request.NoSandbox = true
			m.preferSignedIn()
			m.say(red.Render("Workers now run without a sandbox.") + " Type /sandbox to go back.")
			if m.request.Task != "" {
				return m.start(m.request.Task)
			}
			m.refresh()
			return nil
		}},
	}
	m.interrupt(d)
	m.view.GotoBottom()
}

// ask shows a request for permission. The whole action is in the conversation,
// so that nothing dangerous is cut off.
func (m *model) ask(q questionMsg) {
	m.text = nil
	m.feel(asking)
	m.add(func(width int, _ bool) string {
		return red.Render("⚠ Without a sandbox, the worker wants to do this:") + "\n" + questionView(q.Question, width)
	})
	d := &dialog{title: "Allow this on your computer?", danger: true, text: "The whole action is above; page up and page down scroll."}
	answer := func(id, label string) tea.Cmd {
		q.answer <- id
		m.closeDialog(d)
		m.question = nil
		m.say(dim.Render("You answered: " + label))
		m.calm()
		m.refresh()
		return nil
	}
	for _, o := range q.Options {
		d.choices = append(d.choices, choice{o.ID, oneLine(o.Label), "", func() tea.Cmd { return answer(o.ID, o.Label) }})
	}
	d.cancel = func() tea.Cmd { return answer("", "no") }
	m.question = d
	m.interrupt(d)
	m.view.GotoBottom()
}

// calm ends the asking mood.
func (m *model) calm() {
	if m.running {
		m.feel(working)
	} else {
		m.feel(idle)
	}
}

func (m *model) stopWorker() {
	if !m.running || m.phase == "Stopping" {
		return
	}
	if m.question != nil {
		m.closeDialog(m.question)
		m.question = nil
	}
	m.feel(working)
	m.phase, m.detail = "Stopping", "saving what is done so far"
	m.stop(errStopped)
}

func (m *model) feel(new mood) { m.mood, m.since = new, m.frame }

func tick() tea.Cmd { return tea.Tick(frameTime, func(time.Time) tea.Msg { return tickMsg{} }) }

// short names a folder. chispa's own copies have long paths.
func short(folder string) string {
	folder = worker.Clean(folder)
	if _, rest, ok := strings.Cut(folder, "/chispa/projects/"); ok {
		if _, name, ok := strings.Cut(rest, "/files/"); ok {
			return name + " (worker's copy)"
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		if rest, ok := strings.CutPrefix(folder, home+"/"); ok {
			return "~/" + rest
		}
	}
	return folder
}
