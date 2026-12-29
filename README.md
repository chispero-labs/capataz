# capataz

[![CI](https://github.com/chispero-labs/capataz/actions/workflows/ci.yml/badge.svg)](https://github.com/chispero-labs/capataz/actions/workflows/ci.yml)

Direct a crew of coding agents, using the subscriptions you already pay for and
local models.

A *capataz* is a foreman: it hands out the work and checks the result.

> Early development, with no release yet. One worker can do one task at a time,
> started by hand.

## Use

Needs Git and [crisol](https://github.com/chispero-labs/crisol) 0.1.1 or later.

```sh
capataz doctor
capataz workers
cd ~/code/app
capataz
```

Type a task and watch the worker: what it says, the commands it runs with their
output, and its edits. The next task continues from the last result, without the
worker's memory of the conversation; type `/new` to start from your last commit.

| Key | |
|---|---|
| Enter, Shift+Enter | send the task, add a line |
| Tab | choose another worker |
| Esc | stop the worker and save what it has done |
| ↑ ↓, Page Up, Page Down | scroll |
| Ctrl+O | show all output and changes, or only the first lines |
| Ctrl+C | stop the worker, or close capataz |

To start with a task, or to use capataz in a script:

```sh
capataz run claude "Add a --json option to the list command"
capataz run --plain claude "Add a --json option to the list command"
```

The worker gets a clone of your last commit in a crisol sandbox, where it can do
anything without asking. When it ends, capataz saves its files as one commit on a
new branch, such as `capataz/add-a-json-option-3f9a1c`. Your own files and
current branch do not change. Review the branch before you run its code.

- Uncommitted changes, submodules and Git LFS files are not copied. Files that
  Git ignores are not brought back.
- After 30 minutes, capataz stops the worker and saves what it has done. Change
  this with `capataz run --timeout 1h`.
- Each project and worker has one sandbox, used again for the next task, so you
  sign in once. If a worker is not signed in, capataz shows the command to run.
- Sandboxes may lack your project's tools, such as Go. If a worker waits for a
  download, look for a blocked host with `sbx policy approval ls`.
- The clones, and a log of each worker's last task, are in
  `~/.local/state/capataz`.

## Plan

- One lead agent delegates tasks to workers, starting with one worker at a time.
- Workers are existing agents, such as Claude Code, Mistral Vibe, OpenCode and
  Lumo Code, each with its own login.
- Local models, such as those served by Ollama, run through OpenCode.
- One list of every agent and model you can use.
- Workers can run in [crisol](https://github.com/chispero-labs/crisol) sandboxes.

See [the plan](docs/plan.md) for the design, milestones and release cycle.

## Build

```sh
go install ./cmd/capataz
```

## Release

Push a tag, such as `git tag -a v0.1.0 -m "capataz v0.1.0" && git push origin v0.1.0`.
The workflow publishes the release and updates `chispero-labs/homebrew-tap`, using
the secret `HOMEBREW_TAP_TOKEN`: a fine-grained token with *Contents: write* on the
tap only. Pre-releases, such as `v0.1.0-rc.1`, are not sent to the tap.

## License

[Apache License 2.0](LICENSE)
