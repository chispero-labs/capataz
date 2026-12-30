package worker

import (
	"encoding/json"
	"strings"
	"unicode"

	"github.com/coder/acp-go-sdk"
)

// Run reports what happens as these events. Their text has no control
// characters, which could change what the user's terminal shows.
type (
	// Text is a piece of what the worker says, or thinks.
	Text struct {
		Text    string
		Thought bool
	}
	// Tool is the latest state of one action. Later events with the same ID
	// replace it.
	Tool struct {
		ID, Title string
		Command   string // for shell commands
		Output    string
		Diffs     []Diff
		Known     bool // the input has arrived, so the title is final
		Done      bool
		Failed    bool
	}
	// Plan is the worker's current list of steps.
	Plan []Step
	// Model is what the worker thinks with, such as "Opus 5.6, medium effort".
	Model string
	// Notice is something that the user should know.
	Notice string
	// Log is a line of technical detail from crisol or the agent.
	Log string
)

// Question is a request for permission.
type Question struct {
	Tool    Tool
	Options []Option
}

// Option is one possible answer to a Question.
type Option struct{ ID, Label string }

// Diff is a change to one file. Old is empty for a new file.
type Diff struct{ Path, Old, New string }

// Step is one entry of a Plan.
type Step struct {
	Text         string
	Active, Done bool
}

// model describes the model that a new session starts with, if the agent says.
func model(options []acp.SessionConfigOption) Model {
	current := func(id string) string {
		for _, o := range options {
			if o.Select == nil || string(o.Select.Id) != id {
				continue
			}
			var values []acp.SessionConfigSelectOption
			if l := o.Select.Options.Ungrouped; l != nil {
				values = *l
			}
			if l := o.Select.Options.Grouped; l != nil {
				for _, g := range *l {
					values = append(values, g.Options...)
				}
			}
			for _, v := range values {
				if v.Value == o.Select.CurrentValue {
					return oneLine(v.Name)
				}
			}
		}
		return ""
	}
	name, effort := current("model"), current("effort")
	if name != "" && effort != "" {
		name += ", " + strings.ToLower(effort) + " effort"
	}
	return Model(name)
}

// merge applies an update to t. ACP sends only the fields that changed.
func (t *Tool) merge(u *acp.SessionToolCallUpdate, folder string) {
	if v, ok := u.Title.Value(); ok {
		t.Title = tidy(v, folder)
	}
	if v, ok := u.Status.Value(); ok {
		t.status(v)
	}
	if v, ok := u.RawInput.Value(); ok {
		t.input(v)
	}
	if v, ok := u.Content.Value(); ok {
		t.content(v, folder)
	}
}

func (t *Tool) status(s acp.ToolCallStatus) {
	t.Failed = s == acp.ToolCallStatusFailed
	t.Done = t.Failed || s == acp.ToolCallStatusCompleted
}

func (t *Tool) input(raw json.RawMessage) {
	var in map[string]any
	if json.Unmarshal(raw, &in) != nil || len(in) == 0 {
		return
	}
	t.Known = true
	if c, ok := in["command"].(string); ok {
		t.Command = Clean(c)
	}
}

func (t *Tool) content(list []acp.ToolCallContent, folder string) {
	var text []string
	t.Diffs = nil
	for _, c := range list {
		switch {
		case c.Diff != nil:
			d := Diff{Path: tidy(c.Diff.Path, folder), New: Clean(c.Diff.NewText)}
			if c.Diff.OldText != nil {
				d.Old = Clean(*c.Diff.OldText)
			}
			t.Diffs = append(t.Diffs, d)
		case c.Content != nil && c.Content.Content.Text != nil:
			text = append(text, unfence(Clean(c.Content.Content.Text.Text)))
		}
	}
	t.Output = strings.Join(text, "\n")
}

// unfence removes the Markdown code block that agents put around output.
func unfence(s string) string {
	s = strings.Trim(s, "\n")
	first, rest, ok := strings.Cut(s, "\n")
	if ok && strings.HasPrefix(first, "```") && strings.HasSuffix(rest, "```") {
		return strings.TrimRight(strings.TrimRight(rest, "`"), "\n")
	}
	return s
}

// tidy cleans a title or path, and shortens paths inside the project.
func tidy(s, folder string) string {
	return strings.ReplaceAll(Clean(s), folder+"/", "")
}

func oneLine(s string) string { return strings.Join(strings.Fields(Clean(s)), " ") }

// Clean removes control characters other than newlines and tabs.
func Clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
			return -1
		}
		return r
	}, s)
}
