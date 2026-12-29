// Package ui shows workers at work, on a full screen or as plain text.
package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/chispero-labs/capataz/internal/task"
	"github.com/chispero-labs/capataz/internal/worker"
)

// Options say what the screen starts with.
type Options struct {
	Project string // name, for the title
	Workers []string
	Request task.Request // Task may be empty, to ask for it
	// Run does a task. It is task.Run, except in tests.
	Run func(context.Context, task.Request, func(event any)) (*task.Result, error)
}

// Outcome is what is left when the user closes the screen.
type Outcome struct {
	Results []task.Result // those with a branch
	Err     error         // of the last task
}

var errStopped = errors.New("stopped by you")

// chores is what a foreman's crew does while you wait.
var chores = []string{"Mixing mortar", "Laying bricks", "Reading the blueprint", "Checking the level",
	"Measuring twice", "Raising the scaffold", "Tightening bolts", "Sweeping the site", "Unrolling cable"}

type (
	eventsMsg []any
	doneMsg   struct {
		result *task.Result
		err    error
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
	all           bool // show everything, not only the first lines
	items         []*item
	tools         map[string]*item
	plan          *item
	text          *strings.Builder // what the worker is saying, if it was last
	thought       bool

	running bool
	started time.Time
	steps   int
	phase   string // what capataz is doing; empty while the worker works
	detail  string
	stop    context.CancelCauseFunc
	events  chan any

	view  viewport.Model
	input textarea.Model
	spin  spinner.Model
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

func newModel(o Options) *model {
	m := &model{opts: o, request: o.Request, view: viewport.New(), input: textarea.New(),
		spin: spinner.New(spinner.WithSpinner(spinner.MiniDot), spinner.WithStyle(yellow))}
	if m.request.Worker == "" {
		m.request.Worker = o.Workers[0]
	}
	m.input.ShowLineNumbers = false
	m.input.Prompt = "› "
	m.input.Placeholder = "What should the crew build?"
	m.input.DynamicHeight, m.input.MinHeight, m.input.MaxHeight = true, 1, 6
	m.input.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("shift+enter", "alt+enter", "ctrl+j"))
	return m
}

func (m *model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.input.Focus()}
	if t := m.request.Task; t != "" {
		cmds = append(cmds, m.start(t))
	} else {
		m.say(yellow.Render("The crew is ready.") + " Give it a task. The worker gets its own copy of the project " +
			"in a sandbox, and the result is a new branch. Your files do not change.")
		m.say(dim.Render("Later tasks continue from the last result. Type /new to start again from your last commit."))
	}
	return tea.Batch(cmds...)
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.input.SetWidth(max(10, m.width-4))
		m.redraw()
	case tea.KeyPressMsg:
		if cmd, handled := m.key(msg); handled {
			return m, cmd
		}
	case spinner.TickMsg:
		if !m.running {
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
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
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	m.refresh() // the input may have changed height
	return m, cmd
}

func (m *model) key(k tea.KeyPressMsg) (tea.Cmd, bool) {
	empty := m.input.Value() == ""
	switch s := k.String(); {
	case s == "ctrl+c" && !m.running, s == "ctrl+d" && !m.running && empty:
		return tea.Quit, true
	case s == "ctrl+c" || s == "esc":
		if m.running && m.phase != "Stopping" {
			m.phase, m.detail = "Stopping", "saving what is done so far"
			m.stop(errStopped)
		}
		return nil, true
	case s == "ctrl+o":
		m.all = !m.all
		m.redraw()
		return nil, true
	case s == "tab":
		if !m.running {
			m.nextWorker()
		}
		return nil, true
	case s == "pgup", s == "ctrl+u" && empty:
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
		if m.running || text == "" {
			return nil, true
		}
		m.input.Reset()
		if text == "/new" {
			m.request.Previous = nil
			m.say(dim.Render("The next task starts from your last commit."))
			m.refresh()
			return nil, true
		}
		return m.start(text), true
	}
	return nil, false
}

func (m *model) nextWorker() {
	for i, w := range m.opts.Workers {
		if w == m.request.Worker {
			m.request.Worker = m.opts.Workers[(i+1)%len(m.opts.Workers)]
			return
		}
	}
}

func (m *model) start(text string) tea.Cmd {
	m.request.Task = text
	m.running, m.started, m.steps, m.phase, m.detail = true, time.Now(), 0, "Starting", ""
	m.tools, m.plan, m.text = map[string]*item{}, nil, nil
	m.outcome.Err = nil
	m.add(func(width int, _ bool) string {
		return yellow.Render("› ") + bold.Width(max(1, width-2)).Render(tabs(worker.Clean(text)))
	})
	ctx, stop := context.WithCancelCause(context.Background())
	events := make(chan any, 256)
	m.stop, m.events = stop, events
	request := m.request
	go func() {
		result, err := m.opts.Run(ctx, request, func(e any) { events <- e })
		events <- doneMsg{result, err}
	}()
	m.view.GotoBottom()
	m.refresh()
	return tea.Batch(m.listen(), m.spin.Tick)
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
	}
	if m.phase != "Stopping" {
		m.phase, m.detail = "", "" // the worker is at work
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
		m.text, m.thought = text, e.Thought
		m.add(func(width int, _ bool) string {
			if e.Thought {
				return dim.Italic(true).Width(width).Render(strings.TrimSpace(text.String()))
			}
			return markdown(text.String(), width)
		})
	}
	m.text.WriteString(e.Text)
	m.items[len(m.items)-1].cached = ""
}

func (m *model) finish(d doneMsg) {
	m.stop(nil)
	m.running, m.outcome.Err = false, d.err
	took, steps := time.Since(m.started).Round(time.Second), m.countSteps()
	if r := d.result; r != nil && r.Branch != "" {
		m.request.Previous = r
		m.outcome.Results = append(m.outcome.Results, *r)
		m.add(func(width int, all bool) string {
			head := green.Render("✓ Done")
			if d.err != nil {
				head = yellow.Render("◐ Unfinished work saved")
			}
			return fmt.Sprintf("%s %s\n\n%s\n%s\n\n  Branch  %s\n  Review  git diff HEAD...%s", head,
				dim.Render("in "+took.String()+", "+steps), r.Summary,
				patchView(r.Diff, width, all), cyan.Render(r.Branch), r.Branch)
		})
	} else if d.err == nil {
		m.say(green.Render("✓ Done ") + dim.Render(fmt.Sprintf("in %s. No files changed.", took)))
	}
	if d.err != nil {
		m.add(func(width int, _ bool) string {
			return red.Render("✗ ") + lipgloss.NewStyle().Width(max(1, width-2)).Render(tabs(worker.Clean(d.err.Error())))
		})
	}
}

func (m *model) say(s string) {
	m.add(func(width int, _ bool) string { return lipgloss.NewStyle().Width(width).Render(s) })
}

func (m *model) add(show func(width int, all bool) string) *item {
	it := &item{show: show}
	m.items = append(m.items, it)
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
	m.view.SetHeight(max(1, m.height-5-m.input.Height()))
	m.view.SetContent(lipgloss.NewStyle().PaddingLeft(1).Render(strings.Join(parts, "\n\n")))
	if follow {
		m.view.GotoBottom()
	}
}

func (m *model) View() tea.View {
	if m.width == 0 {
		return tea.NewView("")
	}
	title := yellow.Bold(true).Render(" ▟█▙ capataz") + dim.Render("  "+m.opts.Project+"  ·  ") + cyan.Render(m.request.Worker)
	if p := m.request.Previous; p != nil {
		title += dim.Render("  ·  continues " + p.Branch)
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Yellow).Width(m.width)
	if m.running {
		box = box.BorderForeground(lipgloss.BrightBlack)
	}
	v := tea.NewView(strings.Join([]string{
		cut(title, m.width), dim.Render(strings.Repeat("─", m.width)),
		m.view.View(),
		cut(m.status(), m.width),
		box.Render(m.input.View()),
	}, "\n"))
	v.AltScreen = true
	v.WindowTitle = "capataz · " + m.opts.Project
	return v
}

func (m *model) status() string {
	if !m.running {
		return dim.Render(" enter send · tab worker · ↑↓ scroll · ctrl+o details · /new · ctrl+c quit")
	}
	elapsed := time.Since(m.started)
	phase, detail := m.phase, m.detail
	if phase == "" {
		phase = chores[int(elapsed/(6*time.Second))%len(chores)]
		detail = m.countSteps()
	}
	s := fmt.Sprintf(" %s %s %s", m.spin.View(), yellow.Render(phase+"…"), dim.Render(elapsed.Round(time.Second).String()+" · esc stop"))
	if detail != "" {
		s += dim.Render(" · " + detail)
	}
	return s
}

func (m *model) countSteps() string {
	if m.steps == 1 {
		return "1 step"
	}
	return fmt.Sprintf("%d steps", m.steps)
}
