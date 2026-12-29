package ui

import (
	"fmt"
	"regexp"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/chispero-labs/cedalion/internal/worker"
)

// Only the terminal's own 16 colors, so that they fit light and dark themes.
var (
	yellow = lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	green  = lipgloss.NewStyle().Foreground(lipgloss.Green)
	red    = lipgloss.NewStyle().Foreground(lipgloss.Red)
	cyan   = lipgloss.NewStyle().Foreground(lipgloss.Cyan)
	dim    = lipgloss.NewStyle().Faint(true)
	bold   = lipgloss.NewStyle().Bold(true)
)

// How much is shown until the user asks for everything.
const (
	outputLines = 6
	editLines   = 24
	resultLines = 40
)

var (
	boldText = regexp.MustCompile(`\*\*([^*]+)\*\*`)
	codeText = regexp.MustCompile("`([^`]+)`")
)

// markdown styles the parts of Markdown that agents use most.
func markdown(s string, width int) string {
	var out []string
	code := false
	for l := range strings.SplitSeq(strings.Trim(s, "\n"), "\n") {
		switch {
		case strings.HasPrefix(strings.TrimSpace(l), "```"):
			code = !code
			continue
		case code:
			l = "  " + cyan.Render(tabs(l))
		case strings.HasPrefix(l, "#"):
			l = bold.Render(strings.TrimLeft(l, "# "))
		default:
			l = codeText.ReplaceAllStringFunc(l, func(m string) string { return cyan.Render(strings.Trim(m, "`")) })
			l = boldText.ReplaceAllStringFunc(l, func(m string) string { return bold.Render(strings.Trim(m, "*")) })
		}
		out = append(out, ansi.Wrap(l, width, ""))
	}
	return strings.Join(out, "\n")
}

// toolView shows an action: what it is, its output and its edits.
func toolView(t worker.Tool, width int, all bool) string {
	mark := yellow.Render("●")
	switch {
	case t.Failed:
		mark = red.Render("✗")
	case t.Done:
		mark = green.Render("●")
	}
	title := t.Title
	if t.Command != "" {
		title = "$ " + t.Command
	}
	first, rest, more := strings.Cut(title, "\n")
	out := []string{mark + " " + bold.Render(cut(first, width-2))}
	if more {
		out = append(out, block(plain(split(rest)), width, 4, all)...)
	}
	for _, d := range t.Diffs {
		lines := diffLines(d.Old, d.New)
		added, removed := count(lines)
		out = append(out, "  "+cyan.Render(cut(d.Path, width-16))+dim.Render(fmt.Sprintf("  +%d -%d", added, removed)))
		out = append(out, block(lines, width, editLines, all)...)
	}
	if t.Output != "" && len(t.Diffs) == 0 {
		out = append(out, block(plain(split(t.Output)), width, outputLines, all)...)
	}
	return strings.Join(out, "\n")
}

// block shows lines beside a bar, and only some of them unless all is set.
func block(lines []line, width, limit int, all bool) []string {
	hidden := 0
	if !all && len(lines) > limit+1 {
		lines, hidden = lines[:limit], len(lines)-limit
	}
	bar := dim.Render("  │ ")
	var out []string
	for _, l := range lines {
		text := cut(tabs(l.text), width-6)
		switch l.op {
		case '+':
			text = green.Render("+ " + text)
		case '-':
			text = red.Render("- " + text)
		case '@':
			text = dim.Render("⋯")
		case ' ':
			text = "  " + text
		default:
			text = dim.Render(text)
		}
		out = append(out, bar+text)
	}
	if hidden > 0 {
		out = append(out, bar+dim.Render(fmt.Sprintf("… %d more lines (/details)", hidden)))
	}
	return out
}

// patchView shows the output of git diff.
func patchView(patch string, width int, all bool) string {
	var lines []line
	for _, l := range split(patch) {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			lines = append(lines, line{0, l})
		case strings.HasPrefix(l, "index "), strings.HasPrefix(l, "--- "), strings.HasPrefix(l, "+++ "):
			// The line above already names the file.
		case strings.HasPrefix(l, "+"), strings.HasPrefix(l, "-"), strings.HasPrefix(l, " "):
			lines = append(lines, line{l[0], l[1:]})
		default:
			lines = append(lines, line{0, l})
		}
	}
	return strings.Join(block(lines, width, resultLines, all), "\n")
}

// questionView shows a whole action, with long lines wrapped instead of cut.
func questionView(q worker.Question, width int) string {
	t := q.Tool
	title := t.Title
	if t.Command != "" {
		title = "$ " + t.Command
	}
	out := []string{bold.Render(ansi.Hardwrap(tabs(title), width-2, true))}
	for _, d := range t.Diffs {
		out = append(out, cyan.Render(ansi.Hardwrap(d.Path, width-2, true)))
		for _, l := range diffLines(d.Old, d.New) {
			text := ansi.Hardwrap(string(l.op)+" "+tabs(l.text), width-2, true)
			switch l.op {
			case '+':
				text = green.Render(text)
			case '-':
				text = red.Render(text)
			}
			out = append(out, text)
		}
	}
	if t.Output != "" {
		out = append(out, dim.Render(ansi.Hardwrap(tabs(t.Output), width-2, true)))
	}
	return lipgloss.NewStyle().PaddingLeft(2).Render(strings.Join(out, "\n"))
}

func pad(s string, width int) string {
	return s + strings.Repeat(" ", max(0, width-ansi.StringWidth(s)))
}

func planView(p worker.Plan, width int) string {
	out := []string{bold.Render("Plan")}
	for _, s := range p {
		text := cut(s.Text, width-4)
		switch {
		case s.Done:
			text = green.Render("✓ ") + dim.Render(text)
		case s.Active:
			text = yellow.Render("▸ " + text)
		default:
			text = dim.Render("○ ") + text
		}
		out = append(out, "  "+text)
	}
	return strings.Join(out, "\n")
}

func plain(text []string) []line {
	out := make([]line, len(text))
	for i, t := range text {
		out[i] = line{0, t}
	}
	return out
}

func count(lines []line) (added, removed int) {
	for _, l := range lines {
		switch l.op {
		case '+':
			added++
		case '-':
			removed++
		}
	}
	return added, removed
}

func cut(s string, width int) string { return ansi.Truncate(s, max(1, width), "…") }

func tabs(s string) string { return strings.ReplaceAll(s, "\t", "    ") }
