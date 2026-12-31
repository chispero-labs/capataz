// Package ui shows workers at work, on a full screen or as plain text.
package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/chispero-labs/chispa/internal/site"
	"github.com/chispero-labs/chispa/internal/task"
	"github.com/chispero-labs/chispa/internal/worker"
)

// Options say what the screen starts with.
type Options struct {
	Version string // of chispa
	Dir     string // where the user started chispa
	Project string // name, for the title
	Workers []string
	Request task.Request // Task may be empty, to ask for it
	Name    string       // of the worker file that the request comes from, if any
	// Run does a task. It is task.Run, except in tests.
	Run  func(context.Context, task.Request, func(event any)) (*task.Result, error)
	Site Controller
	// Installed lists the workers that can run without a sandbox.
	Installed func() []string
}

// Outcome is what is left when the user closes the screen.
type Outcome struct {
	Results []task.Result // those with a branch
	Err     error         // of the last task
}

var errStopped = errors.New("stopped by you")

type (
	eventsMsg []any
	tickMsg   struct{}
	doneMsg   struct {
		result *task.Result
		err    error
	}
	// questionMsg waits for an answer: the ID of an option, or "" to refuse.
	questionMsg struct {
		worker.Question
		answer chan string
	}
)

// item is one entry of the conversation. show draws it; the result is kept
// until the width or the amount of detail changes.
type item struct {
	show   func(width int, all bool) string
	cached string
}

type model struct {
	opts    Options
	request task.Request
	outcome Outcome

	width, height int
	fewColours    bool // too few to draw the mascot
	all           bool // show everything, not only the first lines
	items         []*item
	tools         map[string]*item
	plan          *item
	text          *strings.Builder // what the worker is saying, if it was last
	thought       bool

	running bool
	started time.Time
	steps   int
	phase   string // what chispa is doing; empty while the worker works
	detail  string
	stop    context.CancelCauseFunc
	events  chan any

	mode   worker.Mode             // of the current or last session, if known
	cost   worker.Spend            // of the current task
	spent  map[string]worker.Spend // by all tasks here, for each worker and currency
	busy   int                     // commands that are still running, besides the task
	asking bool                    // for the usage
	chosen bool                    // the user picked the worker
	name   string                  // of the worker; its agent, or its worker file
	using  string                  // the model of a worker file, or what the agent took instead
	told   bool                    // the agent said its model in this task
	folder string                  // where the worker works
	frame  int                     // counts time for the animation
	since  int                     // the frame in which the mood changed
	mood   mood
	demo   int // the frame in which the demo started, or 0

	dialogs  []*dialog // the last one is on top
	question *dialog   // the worker's open question, if any
	menu     int       // the selected command while typing one

	site      site.State
	siteErr   error
	siteKnown bool
	loading   bool
	seen      map[string]bool // connections already asked about

	view  viewport.Model
	input textarea.Model
}

// Show opens the screen and returns when the user closes it.
func Show(o Options) (Outcome, error) {
	m := newModel(o)
	_, err := tea.NewProgram(m).Run()
	if m.running { // the screen ended early, for example because of a signal
		m.stop(errStopped)
		for e := range m.events {
			if d, ok := e.(doneMsg); ok {
				m.finish(d)
				break
			}
		}
	}
	return m.outcome, err
}

const placeholder = "What should we build?"

func newModel(o Options) *model {
	m := &model{opts: o, mode: o.Request.Mode, seen: map[string]bool{}, spent: map[string]worker.Spend{}, request: o.Request, view: viewport.New(), input: textarea.New()}
	if m.request.Worker != "" {
		m.chosen = true
	} else {
		m.request.Worker = o.Workers[0]
	}
	m.name, m.using = cmp.Or(o.Name, m.request.Worker), m.request.Model
	m.input.ShowLineNumbers = false
	m.input.Prompt = "› "
	m.input.Placeholder = placeholder
	m.input.DynamicHeight, m.input.MinHeight, m.input.MaxHeight = true, 1, 6
	m.input.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("shift+enter", "alt+enter", "ctrl+j"))
	return m
}

func (m *model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.input.Focus(), tick(), m.load()}
	if m.request.NoSandbox {
		m.request.NoSandbox = false
		m.warn()
	} else if t := m.request.Task; t != "" {
		cmds = append(cmds, m.start(t))
	} else {
		m.say(yellow.Render("Hi, I'm Chispa. You bring the idea, I light the fire.") + " Give me a task. The worker gets its own copy of the project " +
			"in a sandbox, and the result is a new branch. Your files do not change.")
		m.say(dim.Render("Later tasks continue from the last result. Type / to see everything I can do."))
	}
	return tea.Batch(cmds...)
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.input.SetWidth(max(10, m.width-4))
		m.redraw()
	case tea.ColorProfileMsg:
		m.fewColours = msg.Profile < colorprofile.ANSI256
		m.redraw()
	case tea.KeyPressMsg:
		if cmd, handled := m.key(msg); handled {
			return m, cmd
		}
	case tickMsg:
		m.frame++
		if m.mood == happy && m.frame-m.since > 40 {
			m.calm()
		} else if m.mood == idle && m.frame-m.since > 600 {
			m.feel(asleep)
		}
		if m.frame%15 == 0 && (m.live() || m.running && !m.request.NoSandbox) {
			return m, tea.Batch(tick(), m.load())
		}
		return m, tick()
	case siteMsg:
		m.loaded(msg)
		return m, nil
	case usageMsg:
		m.showUsage(msg)
		return m, nil
	case actedMsg:
		if msg.busy {
			m.end(msg.err)
		}
		if msg.err != nil {
			m.fail(msg.err)
		} else {
			m.say(green.Render("✓ ") + msg.done)
		}
		m.refresh()
		return m, m.load()
	case eventsMsg:
		for _, e := range msg {
			if d, ok := e.(doneMsg); ok {
				m.finish(d)
				m.refresh()
				return m, nil
			}
			m.event(e)
		}
		m.refresh()
		return m, m.listen()
	}
	if _, ok := msg.(tea.PasteMsg); ok && m.dialog() != nil {
		return m, nil
	}
	before := m.input.Value()
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if m.input.Value() != before {
		m.menu = 0
	}
	m.refresh() // the input may have changed height
	return m, cmd
}

func (m *model) key(k tea.KeyPressMsg) (tea.Cmd, bool) {
	if m.mood == asleep {
		m.feel(idle)
	}
	s := k.String()
	if s == "ctrl+c" {
		if !m.running {
			return tea.Quit, true
		}
		m.stopWorker()
		return nil, true
	}
	if d := m.dialog(); d != nil {
		return m.dialogKey(d, k), true
	}
	list := m.matches()
	empty := m.input.Value() == ""
	switch {
	case s == "ctrl+d" && !m.running && empty:
		return tea.Quit, true
	case s == "esc":
		if len(list) > 0 {
			m.input.Reset()
			m.refresh()
		} else {
			m.stopWorker()
		}
		return nil, true
	case s == "tab":
		if len(list) > 0 {
			m.input.SetValue(list[m.menu].name)
			m.menu = 0
			m.refresh()
		}
		return nil, true
	case s == "up" && len(list) > 0:
		m.menu = max(0, m.menu-1)
		return nil, true
	case s == "down" && len(list) > 0:
		m.menu = min(len(list)-1, m.menu+1)
		return nil, true
	case s == "pgup":
		m.view.HalfPageUp()
		return nil, true
	case s == "pgdown":
		m.view.HalfPageDown()
		return nil, true
	case s == "up" && empty: // also the mouse wheel, in most terminals
		m.view.ScrollUp(1)
		return nil, true
	case s == "down" && empty:
		m.view.ScrollDown(1)
		return nil, true
	case s == "enter":
		text := strings.TrimSpace(m.input.Value())
		if len(list) > 0 {
			text = list[m.menu].name
		}
		switch strings.ToLower(text) {
		case "exit", "quit", ":q": // as in a shell; no task is called that
			text = "/quit"
		}
		if strings.HasPrefix(text, "/") {
			m.input.Reset()
			m.menu = 0
			cmd := m.command(text)
			m.refresh()
			return cmd, true
		}
		if m.running || text == "" { // the text stays for when the task ends
			return nil, true
		}
		m.input.Reset()
		return m.start(text), true
	}
	return nil, false
}

// live reports whether an open dialog shows what is on the site.
func (m *model) live() bool {
	return slices.ContainsFunc(m.dialogs, func(d *dialog) bool { return d.live != nil })
}

func (m *model) start(text string) tea.Cmd {
	m.request.Task = text
	m.running, m.started, m.steps, m.phase, m.detail = true, time.Now(), 0, "Starting", ""
	m.tools, m.plan, m.text = map[string]*item{}, nil, nil
	m.outcome.Err, m.told = nil, false
	m.mode, m.cost = m.request.Mode, worker.Spend{}
	m.feel(working)
	m.add(func(width int, _ bool) string {
		return yellow.Render("› ") + bold.Width(max(1, width-2)).Render(tabs(worker.Clean(text)))
	})
	ctx, stop := context.WithCancelCause(context.Background())
	events := make(chan any, 256)
	m.stop, m.events = stop, events
	request := m.request
	request.Ask = func(ctx context.Context, q worker.Question) string {
		answer := make(chan string, 1)
		events <- questionMsg{q, answer}
		select {
		case id := <-answer:
			return id
		case <-ctx.Done():
			return ""
		}
	}
	go func() {
		result, err := m.opts.Run(ctx, request, func(e any) { events <- e })
		events <- doneMsg{result, err}
	}()
	m.view.GotoBottom()
	m.refresh()
	return m.listen()
}

// listen waits for events, and takes all there are to draw them together.
func (m *model) listen() tea.Cmd {
	events := m.events
	return func() tea.Msg {
		batch := eventsMsg{<-events}
		for len(batch) < cap(events) {
			select {
			case e := <-events:
				batch = append(batch, e)
			default:
				return batch
			}
		}
		return batch
	}
}

func (m *model) event(event any) {
	switch e := event.(type) {
	case task.Phase:
		if m.phase != "Stopping" {
			m.phase, m.detail = string(e), ""
		}
		return
	case task.Notice:
		m.say(yellow.Render("! ") + string(e))
		return
	case worker.Log:
		m.detail = string(e)
		return
	case worker.Model:
		if m.request.Model != "" {
			m.using, m.told = string(e), true
		}
		if m.request.NoSandbox {
			return
		}
		if m.site.Models == nil {
			m.site.Models = map[string]string{}
		}
		m.site.Models[m.request.Worker] = string(e)
		return
	case worker.Mode:
		m.mode = e
		return
	case worker.Spend:
		m.cost = e
		return
	case task.Folder:
		m.folder = string(e)
		return
	case questionMsg:
		if m.phase == "Stopping" {
			return
		}
		m.ask(e)
		return
	}
	if m.phase != "Stopping" {
		m.phase, m.detail = "", "" // the worker is at work
	}
	if !m.told {
		m.using = "" // it did not let chispa choose, so do not claim that it did
	}
	switch e := event.(type) {
	case worker.Text:
		m.speak(e)
	case worker.Tool:
		m.text = nil
		show := func(width int, all bool) string { return toolView(e, width, all) }
		if it := m.tools[e.ID]; it != nil {
			it.show, it.cached = show, ""
		} else {
			m.steps++
			m.tools[e.ID] = m.add(show)
		}
	case worker.Plan:
		show := func(width int, _ bool) string { return planView(e, width) }
		if m.plan != nil {
			m.plan.show, m.plan.cached = show, ""
		} else {
			m.text = nil
			m.plan = m.add(show)
		}
	}
}

func (m *model) speak(e worker.Text) {
	if m.text == nil || m.thought != e.Thought {
		if strings.TrimSpace(e.Text) == "" {
			return
		}
		text := &strings.Builder{}
		m.add(func(width int, _ bool) string {
			if e.Thought {
				return dim.Italic(true).Width(width).Render(strings.TrimSpace(text.String()))
			}
			return markdown(text.String(), width)
		})
		m.text, m.thought = text, e.Thought
	}
	m.text.WriteString(e.Text)
	m.items[len(m.items)-1].cached = ""
}

func (m *model) finish(d doneMsg) {
	m.stop(nil)
	m.running, m.outcome.Err = false, d.err
	if m.question != nil {
		m.closeDialog(m.question)
		m.question = nil
	}
	m.feel(happy)
	if d.err != nil {
		m.feel(upset)
	}
	took, steps := time.Since(m.started).Round(time.Second).String(), m.countSteps()
	if s := m.cost.String(); s != "" {
		steps += ", " + s
		key := m.request.Worker + " " + m.cost.Currency
		m.cost.Amount += m.spent[key].Amount
		m.spent[key] = m.cost
	}
	if r := d.result; r != nil && r.Branch != "" {
		m.request.Previous = r
		m.outcome.Results = append(m.outcome.Results, *r)
		m.add(func(width int, all bool) string {
			head := green.Render("✓ Done")
			if d.err != nil {
				head = yellow.Render("◐ Unfinished work saved")
			}
			return fmt.Sprintf("%s %s\n\n%s\n%s\n\n  Branch  %s\n  Review  git diff HEAD...%s", head,
				dim.Render("in "+took+", "+steps), r.Summary,
				patchView(r.Diff, width, all), cyan.Render(r.Branch), r.Branch)
		})
	} else if d.err == nil {
		m.say(green.Render("✓ Done ") + dim.Render(fmt.Sprintf("in %s, %s. No files changed.", took, steps)))
	}
	if d.err != nil {
		m.fail(d.err)
		if errors.Is(d.err, worker.ErrSignIn) && !m.request.NoSandbox {
			m.say("Or type " + bold.Render("/login") + " here.")
		}
	}
}

func (m *model) fail(err error) {
	m.add(func(width int, _ bool) string {
		return red.Render("✗ ") + lipgloss.NewStyle().Width(max(1, width-2)).Render(tabs(worker.Clean(err.Error())))
	})
}

func (m *model) say(s string) {
	m.add(func(width int, _ bool) string { return lipgloss.NewStyle().Width(width).Render(s) })
}

func (m *model) add(show func(width int, all bool) string) *item {
	it := &item{show: show}
	m.items = append(m.items, it)
	m.text = nil // what the worker says next comes below
	return it
}

// redraw draws every item again, for a new width or amount of detail.
func (m *model) redraw() {
	for _, it := range m.items {
		it.cached = ""
	}
	m.refresh()
}

// refresh updates the conversation, and follows it unless the user scrolled up.
func (m *model) refresh() {
	if m.width == 0 {
		return
	}
	follow := m.view.AtBottom()
	width := max(20, m.width-2)
	parts := make([]string, len(m.items))
	for i, it := range m.items {
		if it.cached == "" {
			it.cached = it.show(width, m.all)
		}
		parts[i] = it.cached
	}
	m.view.SetWidth(m.width)
	m.view.SetHeight(m.viewHeight())
	m.view.SetContent(lipgloss.NewStyle().PaddingLeft(1).Render(strings.Join(parts, "\n\n")))
	if follow {
		m.view.GotoBottom()
	}
}

func (m *model) View() tea.View {
	if m.width == 0 {
		return tea.NewView("")
	}
	var parts []string
	if m.roomy() {
		parts = append(parts, m.top())
	}
	v := tea.NewView(strings.Join(append(parts, m.view.View(), m.activity(), m.bottom(), m.status()), "\n"))
	v.AltScreen = true
	v.WindowTitle = "chispa · " + m.opts.Project
	return v
}

// bottom is where the user acts: a dialog, or the input with matching commands.
func (m *model) bottom() string {
	if d := m.dialog(); d != nil {
		return d.view(m.width, max(8, m.height*3/5))
	}
	border := lipgloss.Yellow
	if m.running {
		border = lipgloss.BrightBlack
	}
	if m.request.NoSandbox {
		border = lipgloss.Red
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(border).Width(m.width).Render(m.input.View())
	if len(m.matches()) > 0 {
		return m.menuView(m.width, max(3, m.height*2/5)) + "\n" + box
	}
	return box
}

// roomy reports whether the mascot fits, and the terminal has the colours for it.
func (m *model) roomy() bool {
	conversation := 8 // lines it needs
	if m.dialog() != nil {
		conversation = 5
	}
	return !m.fewColours && m.width >= 60 && m.height-3-lipgloss.Height(m.bottom())-mascotHeight >= conversation
}

func (m *model) viewHeight() int {
	h := m.height - 2 - lipgloss.Height(m.bottom()) // the activity and the status
	if m.roomy() {
		h -= mascotHeight + 1
	}
	return max(1, h)
}

// top shows the mascot beside the version, the worker, the folder and what the
// mascot says.
func (m *model) top() string {
	feels, at, title := m.mood, m.frame-m.since, ""
	if m.demo > 0 {
		if d, f, t, ok := demoAt(m.frame - m.demo); ok {
			feels, at, title = d, f, t
		}
	}
	art := strings.Split(drawMascot(feels, at), "\n")
	version := m.opts.Version
	if version != "" && version[0] >= '0' && version[0] <= '9' {
		version = "v" + version
	}
	who, model := m.who(), m.using
	if model == "" && !m.request.NoSandbox {
		model = m.site.Models[m.request.Worker]
	}
	if model != "" {
		who += " · " + model
	}
	if m.request.NoSandbox {
		who += " · " + red.Render("directly on this computer")
	} else {
		if m.mode != "" {
			who += " · " + string(m.mode) + " mode"
		}
		who += dim.Render(" · in a sandbox")
	}
	text := [mascotHeight]string{"", yellow.Bold(true).Render("chispa") + " " + dim.Render(version), who,
		dim.Render(worker.Clean(m.opts.Dir)), cyan.Render(title), "❝ " + saying(feels, m.frame) + " ❞"}
	for i := range art {
		art[i] = cut(art[i]+"  "+text[i], m.width)
	}
	return strings.Join(art, "\n") + "\n" + dim.Render(strings.Repeat("─", m.width))
}

// activity says, above the input, what happens now or what needs the user.
func (m *model) activity() string {
	alert := ""
	n := 0
	for _, a := range m.site.Approvals {
		if a.Here && a.Quiet == site.Ask { // the others are not about this project
			n++
		}
	}
	if n > 0 && m.dialog() == nil {
		alert = yellow.Bold(true).Render(fmt.Sprintf(" ! %s blocked: type /connections", plural(n, "connection")))
	}
	if !m.running {
		return cut(alert, m.width)
	}
	phase, detail := m.phase, m.detail
	if phase == "" {
		phase, detail = m.name+" is working", m.countSteps()
	}
	line := time.Since(m.started).Round(time.Second).String()
	if detail != "" {
		line += " · " + detail
	}
	dots := strings.Repeat(".", 1+m.frame/2%3)
	return cut(alert+" "+yellow.Render(pad(phase+dots, lipgloss.Width(phase)+3))+dim.Render("  "+line+" · esc stops"), m.width)
}

// status says, below the input, who works and on what.
func (m *model) status() string {
	left := " " + cyan.Bold(true).Render("● "+m.who())
	if m.request.NoSandbox {
		left = " " + red.Bold(true).Render("NO SANDBOX") + " " + left
	}
	ready, _ := m.workers()
	switch {
	case !m.running && !m.request.NoSandbox && m.siteKnown && m.siteErr == nil && !slices.Contains(ready, m.request.Worker):
		left += yellow.Render(" (not signed in: /login)")
	case len(ready) > 1:
		others := slices.DeleteFunc(slices.Clone(ready), func(w string) bool { return w == m.request.Worker })
		left += dim.Render("  ○ " + strings.Join(others, "  ○ "))
	}
	left += dim.Render("  │  ") + m.opts.Project
	if p := m.request.Previous; p != nil {
		left += dim.Render("  │  continues " + p.Branch)
	}
	right := dim.Render("/ for commands ")
	if gap := m.width - lipgloss.Width(left) - lipgloss.Width(right); gap >= 2 {
		return left + strings.Repeat(" ", gap) + right
	}
	return cut(left, m.width)
}

func (m *model) countSteps() string { return plural(m.steps, "step") }

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return fmt.Sprintf("%d %ss", n, what)
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
