package ui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// choice is one row of a dialog.
type choice struct {
	id          string // stays the same when a list is loaded again
	label, hint string
	pick        func() tea.Cmd // nil for a row that only informs
}

// dialog is a section that opens above the input: a question or a list. Arrows
// move, enter chooses and esc goes back.
type dialog struct {
	title, text string
	danger      bool
	choices     []choice
	row         int
	live        func() (text string, choices []choice) // for lists that change
	cancel      func() tea.Cmd                         // what esc does besides closing
	// quiet ignores keys until this time, so that nobody chooses by accident
	// while typing when a dialog opens or its rows move.
	quiet time.Time
}

const calm = 700 * time.Millisecond

func (m *model) open(d *dialog) {
	if d.live != nil {
		d.text, d.choices = d.live()
	}
	m.dialogs = append(m.dialogs, d)
	m.refresh()
}

// interrupt opens a dialog that the user did not ask for.
func (m *model) interrupt(d *dialog) {
	d.quiet = time.Now().Add(calm)
	m.open(d)
}

func (m *model) dialog() *dialog {
	if n := len(m.dialogs); n > 0 {
		return m.dialogs[n-1]
	}
	return nil
}

// closeDialog closes d, wherever it is.
func (m *model) closeDialog(d *dialog) {
	m.dialogs = slices.DeleteFunc(m.dialogs, func(x *dialog) bool { return x == d })
	m.refresh()
}

// reload updates lists and keeps the same row selected.
func (m *model) reload() {
	for _, d := range m.dialogs {
		if d.live == nil {
			continue
		}
		selected := ""
		if d.row < len(d.choices) {
			selected = d.choices[d.row].id
		}
		d.text, d.choices = d.live()
		if i := slices.IndexFunc(d.choices, func(c choice) bool { return c.id == selected }); i >= 0 {
			d.row = i
			continue
		}
		d.row = max(0, min(d.row, len(d.choices)-1))
		if selected != "" {
			d.quiet = time.Now().Add(calm)
		}
	}
	m.refresh()
}

func (m *model) dialogKey(d *dialog, k tea.KeyPressMsg) tea.Cmd {
	if now := time.Now(); now.Before(d.quiet) {
		d.quiet = now.Add(calm) // still typing
		return nil
	}
	s := k.String()
	switch s {
	case "esc":
		m.closeDialog(d)
		if d.cancel != nil {
			return d.cancel()
		}
		return nil
	case "up", "shift+tab":
		d.row = max(0, d.row-1)
	case "down", "tab":
		d.row = max(0, min(len(d.choices)-1, d.row+1))
	case "pgup":
		m.view.HalfPageUp()
	case "pgdown":
		m.view.HalfPageDown()
	case "enter":
		return d.choose(d.row)
	default:
		if len(s) == 1 && s[0] >= '1' && s[0] <= '9' {
			return d.choose(int(s[0] - '1'))
		}
	}
	return nil
}

func (d *dialog) choose(i int) tea.Cmd {
	if i < len(d.choices) && d.choices[i].pick != nil {
		return d.choices[i].pick()
	}
	return nil
}

func (d *dialog) view(width, height int) string {
	color, title := lipgloss.Yellow, yellow
	if d.danger {
		color, title = lipgloss.Red, red
	}
	inner := max(10, width-4)
	out := []string{title.Bold(true).Render(cut(d.title, inner))}
	if d.text != "" {
		text := strings.Split(lipgloss.NewStyle().Width(inner).Render(d.text), "\n")
		if room := max(1, height-6-min(len(d.choices), 4)); len(text) > room {
			text = append(text[:room-1], dim.Render("…"))
		}
		out = append(append(out, ""), text...)
	}
	out = append(out, "")
	labels := 0
	for _, c := range d.choices {
		labels = max(labels, lipgloss.Width(c.label))
	}
	from, to := window(len(d.choices), d.row, max(1, height-3-len(out)))
	for i := from; i < to; i++ {
		c := d.choices[i]
		label := pad(c.label, min(labels, inner/2))
		if i == d.row {
			label = yellow.Bold(true).Render("❯ " + fmt.Sprintf("%d. ", i+1) + label)
		} else {
			label = "  " + fmt.Sprintf("%d. ", i+1) + label
		}
		out = append(out, cut(label+"  "+dim.Render(c.hint), inner))
	}
	keys := "↑↓ move · enter choose · esc back"
	if len(d.choices) == 0 {
		keys = "esc back"
	}
	out = append(out, dim.Render(cut(keys, inner)))
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(color).
		Padding(0, 1).Width(width).Render(strings.Join(out, "\n"))
}

// window returns which of n rows to show in the given room.
func window(n, row, room int) (from, to int) {
	if n <= room {
		return 0, n
	}
	from = max(0, min(row-room/2, n-room))
	return from, from + room
}
