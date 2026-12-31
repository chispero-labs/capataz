package ui

import (
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chispero-labs/chispa/internal/crisol"
	"github.com/chispero-labs/chispa/internal/roster"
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
	AddKey(crisol.Key) *exec.Cmd
	RemoveKey(crisol.Key) error
	Usage() (string, error)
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
		busy bool // it came from act
	}
)

// command is something the user can type.
type command struct {
	name, also string // also has other words for it
	hint       string
	busy       bool // also while a worker works
	run        func(m *model, arg string) tea.Cmd
}

func commands() []command {
	return []command{
		{"/connections", "network blocked allow approve approvals firewall internet telemetry", "allow or refuse blocked connections", true, func(m *model, _ string) tea.Cmd { return m.connections() }},
		{"/sandboxes", "site boxes containers crisol sbx delete remove rm ls", "stop, delete or sign in to sandboxes", true, func(m *model, _ string) tea.Cmd { return m.sandboxes() }},
		{"/worker", "agent agents workers model who switch change use", "choose who does the next task", false, (*model).chooseWorker},
		{"/mode", "permission permissions auto ask skip", "choose when workers ask for permission", false, (*model).chooseMode},
		{"/keys", "api key provider providers", "add or delete API keys, several for each provider", false, (*model).keys},
		{"/usage", "quota spend spent cost limits plan credits", "show what your plan, API keys and tasks have used", true, func(m *model, _ string) tea.Cmd { return m.usage() }},
		{"/new", "clear reset restart fresh", "start the next task from your last commit", false, func(m *model, _ string) tea.Cmd {
			m.request.Previous = nil
			m.say(dim.Render("The next task starts from your last commit."))
			return nil
		}},
		{"/details", "verbose more less output diff", "show all output and changes, or only the first lines", true, func(m *model, _ string) tea.Cmd {
			m.all = !m.all
			m.redraw()
			return nil
		}},
		{"/login", "signin sign-in auth account", "sign the worker in", false, func(m *model, _ string) tea.Cmd { return m.loginWorker() }},
		{"/stop", "cancel abort interrupt kill halt", "stop the worker and save what it has done (or press esc)", true, func(m *model, _ string) tea.Cmd {
			m.stopWorker()
			return nil
		}},
		{"/nosandbox", "no-sandbox unsafe local uncontained yolo", "run workers directly on this computer: dangerous", false, func(m *model, _ string) tea.Cmd {
			if !m.request.NoSandbox {
				m.request.Task = ""
				m.warn()
			}
			return nil
		}},
		{"/sandbox", "safe contained", "run workers in sandboxes again", false, func(m *model, _ string) tea.Cmd {
			m.request.NoSandbox = false
			m.preferSignedIn()
			m.say(green.Render("✓ ") + "Workers run in sandboxes.")
			return nil
		}},
		{"/demo", "mascot pet chispero animation moods states show", "show every mood of the mascot, one by one", true, func(m *model, _ string) tea.Cmd {
			m.demo = max(1, m.frame)
			if !m.roomy() {
				m.say("The mascot needs a bigger window, and a terminal with 256 colours.")
			}
			return nil
		}},
		{"/help", "commands ? h man", "list the commands", true, func(m *model, _ string) tea.Cmd {
			var out []string
			for _, c := range commands() {
				out = append(out, yellow.Render(pad(c.name, 14))+c.hint)
			}
			m.say(strings.Join(out, "\n") + "\n\n" + dim.Render("shift+enter adds a line · ↑↓ and page up, page down scroll"))
			return nil
		}},
		{"/quit", "exit q bye close leave", "close chispa", false, func(*model, string) tea.Cmd { return tea.Quit }},
	}
}

// match is a command that fits, and the other word that the user typed for it.
type match struct {
	command
	word string
}

// search finds commands by name, other words for them, small typing mistakes
// and, last, their descriptions. The best come first.
func search(text string) []match {
	text = strings.ToLower(strings.TrimPrefix(text, "/"))
	var found [7][]match
	for _, c := range commands() {
		name := strings.TrimPrefix(c.name, "/")
		rank, word := len(found), ""
		better := func(r int, w string) {
			if r < rank {
				rank, word = r, w
			}
		}
		switch {
		case name == text:
			better(0, "")
		case strings.HasPrefix(name, text):
			better(2, "")
		case strings.Contains(name, text):
			better(4, "")
		case mistyped(text, name):
			better(5, "")
		}
		for _, w := range strings.Fields(c.also) {
			switch {
			case w == text:
				better(1, w)
			case strings.HasPrefix(w, text):
				better(3, w)
			case mistyped(text, w):
				better(5, w)
			}
		}
		if len(text) >= 3 && strings.Contains(strings.ToLower(c.hint), text) {
			better(6, "")
		}
		if rank < len(found) {
			found[rank] = append(found[rank], match{c, word})
		}
	}
	return slices.Concat(found[:]...)
}

// mistyped reports whether one wrong, missing, extra or swapped letter turns
// text into word.
func mistyped(text, word string) bool {
	if len(text) < 4 || text == word {
		return false
	}
	i := 0
	for i < len(text) && i < len(word) && text[i] == word[i] {
		i++
	}
	a, b := text[i:], word[i:]
	switch len(a) - len(b) {
	case 0:
		return a[1:] == b[1:] || len(a) > 1 && a[0] == b[1] && a[1] == b[0] && a[2:] == b[2:]
	case 1:
		return a[1:] == b
	case -1:
		return a == b[1:]
	}
	return false
}

// matches lists the commands that fit what the user has typed so far.
func (m *model) matches() []match {
	text := m.input.Value()
	if !strings.HasPrefix(text, "/") || strings.ContainsAny(text, " \n") {
		return nil
	}
	return search(text)
}

func (m *model) command(text string) tea.Cmd {
	name, arg, _ := strings.Cut(text, " ")
	found := search(name)
	if len(found) == 0 {
		m.say("I don't know " + worker.Clean(name) + ". Type / to see what I can do.")
		return nil
	}
	c := found[0]
	if typed := strings.ToLower(strings.TrimPrefix(name, "/")); "/"+typed != c.name && typed != c.word {
		m.say("I don't know " + worker.Clean(name) + ". Did you mean " + bold.Render(c.name) + "?")
		return nil
	}
	if m.running && !c.busy {
		m.say(yellow.Render("! ") + c.name + " has to wait until the task ends. /stop ends it now.")
		return nil
	}
	return c.run(m, strings.TrimSpace(arg))
}

// menuView shows the commands that match, above the input.
func (m *model) menuView(width, height int) string {
	list := m.matches()
	var out []string
	from, to := window(len(list), m.menu, max(1, height))
	for i := from; i < to; i++ {
		name, hint := pad(list[i].name, 14), list[i].hint
		if w := list[i].word; w != "" {
			hint = "(" + w + ") " + hint
		}
		if i == m.menu {
			name = yellow.Bold(true).Render("❯ " + name)
		} else {
			name = "  " + name
		}
		out = append(out, cut(" "+name+dim.Render(hint), width))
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

// connections is the list of blocked connections, of this project or of all
// sandboxes.
func (m *model) connections() tea.Cmd {
	all := false
	d := &dialog{title: "Blocked connections in this project"}
	d.live = func() (string, []choice) {
		var out []choice
		others := 0
		for _, a := range m.site.Approvals {
			if !a.Here {
				others++
				if !all {
					continue
				}
			}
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
		text := m.listText(len(out), "Nothing is blocked. When a sandbox tries to reach a new address, it waits here for you.")
		if others > 0 {
			label, hint := "Show all sandboxes…", plural(others, "more connection")
			if all {
				label, hint = "Show only this project", ""
			}
			out = append(out, choice{"scope", label, hint, func() tea.Cmd {
				all = !all
				d.title = "Blocked connections in this project"
				if all {
					d.title = "Blocked connections in all sandboxes"
				}
				m.reload()
				return nil
			}})
		}
		return text, out
	}
	m.open(d)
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
	m.begin()
	return func() tea.Msg { return actedMsg{done, f(), true} }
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
		return actedMsg{done: "Login finished: " + agent, err: err}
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
		m.use(agent(ready[0]))
	}
}

func (m *model) choose(w roster.Worker) {
	m.use(w)
	m.chosen, m.mode = true, m.request.Mode
	m.say(green.Render("✓ ") + m.who() + " does the next task.")
	if _, others := m.workers(); slices.Contains(others, w.Agent) && m.siteKnown && m.siteErr == nil {
		m.say(yellow.Render("! ") + w.Agent + " does not seem to be signed in. Type " + bold.Render("/login") + ".")
	}
}

// chooseWorker lists the worker files and then the agents, or takes the one
// with the name.
func (m *model) chooseWorker(name string) tea.Cmd {
	list, fileErr := roster.Load(m.opts.Workers)
	files := slices.DeleteFunc(list, func(w roster.Worker) bool { return w.Name == w.Agent })
	ready, others := m.workers()
	if name != "" {
		if i := slices.IndexFunc(files, func(w roster.Worker) bool { return w.Name == name }); i >= 0 &&
			(slices.Contains(ready, files[i].Agent) || slices.Contains(others, files[i].Agent)) {
			m.choose(files[i])
		} else if slices.Contains(ready, name) || slices.Contains(others, name) {
			m.choose(agent(name))
		} else {
			m.say(worker.Clean(name) + " is not available. Type /worker to see who is.")
			if fileErr != nil {
				m.say(yellow.Render("! ") + worker.Clean(fileErr.Error()))
			}
		}
		return nil
	}
	d := &dialog{title: "Who does the next task?"}
	d.live = func() (string, []choice) {
		ready, others := m.workers()
		var out []choice
		add := func(w roster.Worker, hints ...string) {
			if w.Name == m.name {
				hints = slices.Insert(hints, 1, "chosen now")
			}
			out = append(out, choice{w.Name, w.Name, strings.Join(hints, ", "), func() tea.Cmd {
				m.closeDialog(d)
				m.choose(w)
				m.refresh()
				return nil
			}})
		}
		for _, w := range files {
			who := w.Agent
			if w.Model != "" {
				who += " · " + w.Model
			}
			switch {
			case slices.Contains(ready, w.Agent):
				add(w, who, w.Description)
			case slices.Contains(others, w.Agent) && m.siteKnown:
				add(w, who, "not signed in", w.Description)
			}
		}
		for _, name := range ready {
			hint := "signed in"
			if m.request.NoSandbox {
				hint = "installed"
			}
			add(agent(name), hint)
		}
		if len(others) > 0 && m.siteKnown {
			out = append(out, choice{"+", "Sign in to another…", strings.Join(others, ", "), func() tea.Cmd {
				m.open(m.signIn(d))
				return nil
			}})
		}
		text := ""
		if !m.request.NoSandbox {
			text = m.listText(len(ready), "Nobody is signed in yet.")
		} else if len(ready) == 0 {
			text = "None of the workers is installed on this computer."
		}
		if fileErr != nil {
			text = strings.TrimPrefix(text+"\n"+yellow.Render("! ")+worker.Clean(fileErr.Error()), "\n")
		}
		return text, out
	}
	m.open(d)
	d.row = max(0, slices.IndexFunc(d.choices, func(c choice) bool { return c.id == m.name }))
	return m.load()
}

// signIn lists the workers without a known login, on top of the list parent.
func (m *model) signIn(parent *dialog) *dialog {
	d := &dialog{title: "Sign in to which worker?",
		text: "Claude's login works in all projects. The others ask whether it is for all projects or only this one. OpenCode can also use the API keys in /keys."}
	_, others := m.workers()
	for _, w := range others {
		d.choices = append(d.choices, choice{w, w, "", func() tea.Cmd {
			m.closeDialog(d)
			m.closeDialog(parent)
			m.use(agent(w))
			m.chosen = true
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
	head, title := yellow.Render("? The worker wants to do this in its sandbox:"), "Allow this in the sandbox?"
	if m.request.NoSandbox {
		head, title = red.Render("⚠ Without a sandbox, the worker wants to do this:"), "Allow this on your computer?"
	}
	m.add(func(width int, _ bool) string {
		return head + "\n" + questionView(q.Question, width)
	})
	d := &dialog{title: title, danger: m.request.NoSandbox, text: "The whole action is above; page up and page down scroll."}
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

// begin shows that chispa works on a command, until end.
func (m *model) begin() {
	m.busy++
	if !m.running {
		m.feel(working)
	}
}

func (m *model) end(err error) {
	m.busy--
	switch {
	case m.running || m.busy > 0:
	case err != nil:
		m.feel(upset)
	default:
		m.feel(happy)
	}
}

// calm ends the asking and happy moods.
func (m *model) calm() {
	if m.running || m.busy > 0 {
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

// use sets who does the next task, with the model and instructions of a worker
// file, or without any for an agent.
func (m *model) use(w roster.Worker) {
	m.name, m.using = w.Name, w.Model
	m.request.Worker, m.request.Model, m.request.Instructions = w.Agent, w.Model, w.Instructions
}

func agent(name string) roster.Worker { return roster.Worker{Name: name, Agent: name} }

// who names the worker, and its agent if that is something else.
func (m *model) who() string {
	if m.name != m.request.Worker {
		return m.name + " (" + m.request.Worker + ")"
	}
	return m.name
}
