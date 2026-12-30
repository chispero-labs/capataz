package worker

import (
	"context"
	"fmt"

	"github.com/coder/acp-go-sdk"
)

// Mode is when a worker asks for permission. As an event, it is the mode of the
// session, or "" if the worker decides that itself.
type Mode string

const (
	// Auto lets the worker check its actions itself.
	Auto Mode = "auto"
	// Ask passes every question of the worker on to the user.
	Ask Mode = "ask"
	// Skip turns the worker's questions off.
	Skip Mode = "skip"
)

// Modes are the values that the user can choose, as in crisol's configuration.
var Modes = []Mode{Auto, Ask, Skip}

// modeIDs are the names that Claude uses over ACP. The others have no such
// modes, or call them differently.
var modeIDs = map[Mode]acp.SessionModeId{Auto: "auto", Ask: "default", Skip: "bypassPermissions"}

// known returns the Mode for an ACP mode. It leaves out "default", because a
// worker may be in it while chispa allows everything.
func known(id acp.SessionModeId) Mode {
	for _, m := range []Mode{Auto, Skip} {
		if modeIDs[m] == id {
			return m
		}
	}
	return ""
}

// setMode puts a new session in the mode that the user wants, if any.
func setMode(ctx context.Context, conn *acp.ClientSideConnection, s acp.NewSessionResponse, want Mode, events *emitter) error {
	var now acp.SessionModeId
	offered := false
	if s.Modes != nil {
		now = s.Modes.CurrentModeId
		for _, m := range s.Modes.AvailableModes {
			offered = offered || m.Id == modeIDs[want]
		}
	}
	switch {
	case want == "":
		events.emit(known(now))
		return nil
	case !offered && want == Ask:
		events.emit(Notice("This worker has no ask mode. chispa passes its questions on, but the worker decides what it asks."))
		events.emit(Ask)
		return nil
	case !offered:
		events.emit(Notice(fmt.Sprintf("This worker does not offer the %s mode, so it uses its own setting.", want)))
		events.emit(known(now))
		return nil
	case now != modeIDs[want]:
		if _, err := conn.SetSessionMode(ctx, acp.SetSessionModeRequest{SessionId: s.SessionId, ModeId: modeIDs[want]}); err != nil {
			return fmt.Errorf("it refused the %s mode: %w", want, err)
		}
	}
	events.emit(want)
	return nil
}
