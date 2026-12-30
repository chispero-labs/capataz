package worker

import (
	"context"
	"fmt"
	"strings"

	"github.com/coder/acp-go-sdk"
)

const modelOption = "model"

// choices returns the values of a session's option, and the current one.
func choices(options []acp.SessionConfigOption, id string) (values []acp.SessionConfigSelectOption, now acp.SessionConfigValueId, ok bool) {
	for _, o := range options {
		if o.Select == nil || string(o.Select.Id) != id {
			continue
		}
		if l := o.Select.Options.Ungrouped; l != nil {
			values = append(values, *l...)
		}
		if l := o.Select.Options.Grouped; l != nil {
			for _, g := range *l {
				values = append(values, g.Options...)
			}
		}
		return values, o.Select.CurrentValue, true
	}
	return nil, "", false
}

// model describes the model of a session, if the agent says.
func model(options []acp.SessionConfigOption) Model {
	current := func(id string) string {
		values, now, _ := choices(options, id)
		for _, v := range values {
			if v.Value == now {
				return oneLine(v.Name)
			}
		}
		return ""
	}
	name, effort := current(modelOption), current("effort")
	if name != "" && effort != "" {
		name += ", " + strings.ToLower(effort) + " effort"
	}
	return Model(name)
}

// setModel changes the model of a new session to the one that the user wants, if
// any: its value, such as mistral/devstral, or the name that the agent shows. A
// model that the agent does not have is an error, because another one could cost
// more. It returns the session's options.
func setModel(ctx context.Context, conn *acp.ClientSideConnection, s acp.NewSessionResponse, want string, events *emitter) ([]acp.SessionConfigOption, error) {
	if want == "" {
		return s.ConfigOptions, nil
	}
	values, now, ok := choices(s.ConfigOptions, modelOption)
	if !ok {
		events.emit(Notice(fmt.Sprintf("This worker does not let chispa choose its model, so it uses its own instead of %s.", oneLine(want))))
		return s.ConfigOptions, nil
	}
	found := -1
	for i, v := range values {
		if string(v.Value) == want {
			found = i
			break
		}
		if found < 0 && (strings.EqualFold(string(v.Value), want) || strings.EqualFold(oneLine(v.Name), want)) {
			found = i
		}
	}
	if found < 0 {
		var names []string
		for _, v := range values[:min(len(values), 20)] {
			names = append(names, string(v.Value))
		}
		if n := len(values) - len(names); n > 0 {
			names = append(names, fmt.Sprintf("and %d more", n))
		}
		return nil, fmt.Errorf("it has no model %q; it offers %s", want, strings.Join(names, ", "))
	}
	if values[found].Value == now {
		return s.ConfigOptions, nil
	}
	r, err := conn.SetSessionConfigOption(ctx, acp.SetSessionConfigOptionRequest{ValueId: &acp.SetSessionConfigOptionValueId{
		SessionId: s.SessionId, ConfigId: modelOption, Value: values[found].Value}})
	if err != nil {
		return nil, fmt.Errorf("it refused the model %s: %w", want, err)
	}
	return r.ConfigOptions, nil
}
