package worker

import (
	"bytes"
	"context"
	"strings"
	"sync"

	"github.com/coder/acp-go-sdk"
)

// client answers what the agent asks for.
type client struct {
	*emitter
	folder string
	ask    func(Question) string
	mu     sync.Mutex
	tools  map[string]*Tool // by id
}

// RequestPermission asks the user, or allows the action once if ask is nil. The
// sandbox is the boundary then.
func (c *client) RequestPermission(_ context.Context, r acp.RequestPermissionRequest) (acp.RequestPermissionResponse, error) {
	if c.ask != nil {
		return c.askUser(r), nil
	}
	for _, kind := range []acp.PermissionOptionKind{acp.PermissionOptionKindAllowOnce, acp.PermissionOptionKindAllowAlways} {
		for _, o := range r.Options {
			if o.Kind == kind {
				return acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{
					Selected: &acp.RequestPermissionOutcomeSelected{OptionId: o.OptionId}}}, nil
			}
		}
	}
	return acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{
		Cancelled: &acp.RequestPermissionOutcomeCancelled{}}}, nil
}

func (c *client) askUser(r acp.RequestPermissionRequest) acp.RequestPermissionResponse {
	c.mu.Lock()
	q := Question{Tool: Tool{ID: string(r.ToolCall.ToolCallId)}}
	if t := c.tools[q.Tool.ID]; t != nil {
		q.Tool = *t
	}
	c.mu.Unlock()
	q.Tool.merge(&acp.SessionToolCallUpdate{Title: r.ToolCall.Title, RawInput: r.ToolCall.RawInput, Content: r.ToolCall.Content}, c.folder)
	reject := ""
	for _, o := range r.Options {
		q.Options = append(q.Options, Option{ID: string(o.OptionId), Label: Clean(o.Name)})
		if o.Kind == acp.PermissionOptionKindRejectOnce {
			reject = string(o.OptionId)
		}
	}
	id := c.ask(q)
	if id == "" {
		id = reject
	}
	if id == "" {
		return acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{Cancelled: &acp.RequestPermissionOutcomeCancelled{}}}
	}
	return acp.RequestPermissionResponse{Outcome: acp.RequestPermissionOutcome{
		Selected: &acp.RequestPermissionOutcomeSelected{OptionId: acp.PermissionOptionId(id)}}}
}

func (c *client) SessionUpdate(_ context.Context, n acp.SessionNotification) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch u := n.Update; {
	case u.AgentMessageChunk != nil && u.AgentMessageChunk.Content.Text != nil:
		c.emit(Text{Text: Clean(u.AgentMessageChunk.Content.Text.Text)})
	case u.AgentThoughtChunk != nil && u.AgentThoughtChunk.Content.Text != nil:
		c.emit(Text{Text: Clean(u.AgentThoughtChunk.Content.Text.Text), Thought: true})
	case u.ToolCall != nil:
		t := &Tool{ID: string(u.ToolCall.ToolCallId), Title: tidy(u.ToolCall.Title, c.folder)}
		t.status(u.ToolCall.Status)
		t.input(u.ToolCall.RawInput)
		t.content(u.ToolCall.Content, c.folder)
		c.tools[t.ID] = t
		c.emit(*t)
	case u.ToolCallUpdate != nil:
		if t := c.tools[string(u.ToolCallUpdate.ToolCallId)]; t != nil {
			t.merge(u.ToolCallUpdate, c.folder)
			c.emit(*t)
		}
	case u.Plan != nil:
		var p Plan
		for _, e := range u.Plan.Entries {
			p = append(p, Step{Text: Clean(e.Content), Active: e.Status == acp.PlanEntryStatusInProgress,
				Done: e.Status == acp.PlanEntryStatusCompleted})
		}
		c.emit(p)
	case u.UsageUpdate != nil:
		if s, ok := spend(u.UsageUpdate.Cost); ok {
			c.emit(s)
		}
	case u.CurrentModeUpdate != nil && c.ask == nil:
		c.emit(known(u.CurrentModeUpdate.CurrentModeId))
	}
	return nil
}

// Nobody is there to answer questions.
func (c *client) CreateElicitation(context.Context, acp.CreateElicitationRequest) (acp.CreateElicitationResponse, error) {
	return acp.CreateElicitationResponse{Decline: &acp.CreateElicitationDecline{Action: "decline"}}, nil
}

func (c *client) CompleteElicitation(context.Context, acp.CompleteElicitationNotification) error {
	return nil
}

// The agent must use the files and terminals in its sandbox, not the user's.

func (c *client) ReadTextFile(context.Context, acp.ReadTextFileRequest) (r acp.ReadTextFileResponse, err error) {
	return r, acp.NewMethodNotFound(acp.ClientMethodFsReadTextFile)
}

func (c *client) WriteTextFile(context.Context, acp.WriteTextFileRequest) (r acp.WriteTextFileResponse, err error) {
	return r, acp.NewMethodNotFound(acp.ClientMethodFsWriteTextFile)
}

func (c *client) CreateTerminal(context.Context, acp.CreateTerminalRequest) (r acp.CreateTerminalResponse, err error) {
	return r, acp.NewMethodNotFound(acp.ClientMethodTerminalCreate)
}

func (c *client) KillTerminal(context.Context, acp.KillTerminalRequest) (r acp.KillTerminalResponse, err error) {
	return r, acp.NewMethodNotFound(acp.ClientMethodTerminalKill)
}

func (c *client) TerminalOutput(context.Context, acp.TerminalOutputRequest) (r acp.TerminalOutputResponse, err error) {
	return r, acp.NewMethodNotFound(acp.ClientMethodTerminalOutput)
}

func (c *client) ReleaseTerminal(context.Context, acp.ReleaseTerminalRequest) (r acp.ReleaseTerminalResponse, err error) {
	return r, acp.NewMethodNotFound(acp.ClientMethodTerminalRelease)
}

func (c *client) WaitForTerminalExit(context.Context, acp.WaitForTerminalExitRequest) (r acp.WaitForTerminalExitResponse, err error) {
	return r, acp.NewMethodNotFound(acp.ClientMethodTerminalWaitForExit)
}

// emitter sends events one at a time.
type emitter struct {
	mu   sync.Mutex
	send func(event any)
}

func (e *emitter) emit(event any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.send(event)
}

// lines turns what is written to it into Log events.
type lines struct {
	*emitter
	rest []byte
}

func (l *lines) Write(b []byte) (int, error) {
	l.rest = append(l.rest, b...)
	for {
		line, rest, ok := bytes.Cut(l.rest, []byte("\n"))
		if !ok {
			return len(b), nil
		}
		l.rest = rest
		if s := strings.TrimSpace(Clean(string(line))); s != "" {
			l.emit(Log(s))
		}
	}
}
