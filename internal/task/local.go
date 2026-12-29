package task

import (
	"fmt"
	"maps"
	"os/exec"
	"slices"
)

// Risks explains what it means to run a worker without a sandbox.
const Risks = `WITHOUT A SANDBOX, the worker runs as you, directly on this computer. It can:
  - read, change and delete any of your files, not only its copy of the project
  - use your logins: SSH and cloud keys, GitHub, browsers, password files
  - send what it reads anywhere on the internet
A mistake, or instructions hidden in a file or web page it reads, is enough.
chispa passes on the worker's questions, but its own settings decide when it asks.`

// local has the commands that serve each agent over ACP on this computer.
var local = map[string]struct {
	command []string
	install string
}{
	"claude":   {[]string{"claude-agent-acp"}, "npm install -g @agentclientprotocol/claude-agent-acp"},
	"copilot":  {[]string{"copilot", "--acp"}, ""},
	"kiro":     {[]string{"kiro-cli", "acp"}, ""},
	"lumo":     {[]string{"lumo", "acp"}, ""},
	"mistral":  {[]string{"vibe-acp"}, ""},
	"opencode": {[]string{"opencode", "acp"}, ""},
}

// LocalWorkers lists the workers that can run without a sandbox.
func LocalWorkers() []string { return slices.Sorted(maps.Keys(local)) }

// Installed lists the workers that are on this computer.
func Installed() []string {
	return slices.DeleteFunc(LocalWorkers(), func(name string) bool {
		_, err := exec.LookPath(local[name].command[0])
		return err != nil
	})
}

func localCommand(name, folder string) (*exec.Cmd, error) {
	l, ok := local[name]
	if !ok {
		return nil, fmt.Errorf("chispa cannot run %s without a sandbox", name)
	}
	path, err := exec.LookPath(l.command[0])
	if err != nil {
		if l.install != "" {
			return nil, fmt.Errorf("%s is not installed on this computer; run: %s", l.command[0], l.install)
		}
		return nil, fmt.Errorf("%s is not installed on this computer", l.command[0])
	}
	cmd := exec.Command(path, l.command[1:]...)
	cmd.Dir = folder
	return cmd, nil
}
