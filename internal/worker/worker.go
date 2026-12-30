// Package worker gives a task to a coding agent over the Agent Client Protocol.
package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/coder/acp-go-sdk"
)

// ErrSignIn means that the agent has no login.
var ErrSignIn = errors.New("the worker is not signed in")

// grace is how long a worker gets to stop by itself. crisol gives the agent 10
// seconds, so wait a little longer.
const grace = 15 * time.Second

// Job is what an agent has to do.
type Job struct {
	Folder string // where it works
	Task   string
	Model  string // empty leaves it to the agent
	Mode   Mode   // empty leaves it to the agent
}

// Run starts cmd and gives its agent one job. It reports progress to
// emit, one event at a time. When ctx ends, it asks the agent to stop.
//
// With the mode Ask, ask answers the agent's requests for permission with the ID of an option, or "" to refuse. In
// all others, Run allows everything, so cmd must run the agent in a sandbox.
func Run(ctx context.Context, cmd *exec.Cmd, job Job, emit func(event any), ask func(Question) string) error {
	if job.Mode != Ask {
		ask = nil
	} else if ask == nil {
		ask = func(Question) string { return "" }
	}
	events := &emitter{send: emit}
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, stdoutWriter, err := os.Pipe()
	if err != nil {
		return err
	}
	defer stdout.Close()
	cmd.Stdout, cmd.Stderr = stdoutWriter, &lines{emitter: events}
	// A separate group, so that Ctrl-C reaches chispa first and the agent can
	// stop in its own time.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = time.Second
	err = cmd.Start()
	stdoutWriter.Close()
	if err != nil {
		return err
	}
	exited := make(chan struct{})
	var exitErr error
	go func() {
		exitErr = cmd.Wait()
		close(exited)
	}()

	conn := acp.NewClientSideConnection(&client{emitter: events, folder: job.Folder, ask: ask, tools: map[string]*Tool{}}, in, stdout)
	conn.SetLogger(slog.New(slog.DiscardHandler))
	session := make(chan acp.SessionId, 1)
	done := make(chan error, 1)
	go func() { done <- converse(context.WithoutCancel(ctx), conn, job, events, session) }()

	select {
	case err = <-done:
	case <-ctx.Done():
		select {
		case id := <-session:
			_ = conn.Cancel(context.WithoutCancel(ctx), acp.CancelNotification{SessionId: id})
			select {
			case <-done:
			case <-time.After(grace):
			}
		default: // still starting
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		}
		err = context.Cause(ctx)
	}

	in.Close() // asks the agent to exit
	select {
	case <-exited:
	case <-time.After(grace):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-exited
	}
	if ask != nil {
		// There may be no sandbox to end what the agent left running.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	var request *acp.RequestError
	switch {
	case err == nil || ctx.Err() != nil:
		return err
	case errors.As(err, &request) && request.Code == -32000:
		return ErrSignIn
	case exitErr != nil:
		return fmt.Errorf("the worker stopped: %w", exitErr)
	default:
		return fmt.Errorf("the worker failed: %s", Clean(err.Error()))
	}
}

func converse(ctx context.Context, conn *acp.ClientSideConnection, job Job, events *emitter, session chan<- acp.SessionId) error {
	// No capabilities: files and terminals belong in the sandbox.
	_, err := conn.Initialize(ctx, acp.InitializeRequest{ProtocolVersion: acp.ProtocolVersionNumber})
	if err != nil {
		return err
	}
	s, err := conn.NewSession(ctx, acp.NewSessionRequest{Cwd: job.Folder, McpServers: []acp.McpServer{}})
	if err != nil {
		return err
	}
	options, err := setModel(ctx, conn, s, job.Model, events)
	if err != nil {
		return err
	}
	if m := model(options); m != "" {
		events.emit(m)
	}
	if err := setMode(ctx, conn, s, job.Mode, events); err != nil {
		return err
	}
	session <- s.SessionId
	r, err := conn.Prompt(ctx, acp.PromptRequest{SessionId: s.SessionId, Prompt: []acp.ContentBlock{acp.TextBlock(job.Task)}})
	if err != nil {
		return err
	}
	if r.StopReason != acp.StopReasonEndTurn {
		return fmt.Errorf("it stopped early (%s)", r.StopReason)
	}
	return nil
}
