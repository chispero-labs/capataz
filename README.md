# chispa

[![CI](https://github.com/chispero-labs/chispa/actions/workflows/ci.yml/badge.svg)](https://github.com/chispero-labs/chispa/actions/workflows/ci.yml)

Direct a crew of coding agents. Each one works with your own login, or, later,
with local models.

*Chispa* is Spanish for spark. You bring the spark, and the agents do the heavy
work.

> Early development, with no release yet. One worker can do one task at a time,
> started by hand.

## Install

Needs Git and [crisol](https://github.com/chispero-labs/crisol) 0.1.1 or later.

Until the first release, build it with Go 1.27 or later:

```sh
go install github.com/chispero-labs/chispa/cmd/chispa@main
```

From v0.1.0, with Homebrew:

```sh
brew trust chispero-labs/tap
brew install chispero-labs/tap/chispa
```

Then check it with `chispa doctor`.

Whether a subscription covers an agent that another program starts depends on
its provider. For Claude, this is
[not clear yet](docs/plan.md#claude-subscriptions).

## Use

```sh
cd ~/code/app
chispa
```

Type a task and watch the worker: what it says, the commands it runs with their
output, and its edits. The next task continues from the last result, without the
worker's memory of the conversation; type `/new` to start from your last commit.
The top shows the version, the worker with the model it used last, and the
folder. The line at the bottom shows who works, who else is signed in, and the
project.

Type `/` for a menu of commands. It also finds other words, such as `/exit` or
`/agent`, and small typing mistakes:

| Command | |
|---|---|
| `/connections` | allow or refuse connections that a sandbox was denied |
| `/sandboxes` | all sbx sandboxes, also those you made with crisol or sbx: stop, delete, sign in |
| `/worker` | choose who does the next task, from the workers that are signed in, or sign in to another |
| `/details` | show all output and changes, or only the first lines |
| `/demo` | show every mood of the mascot, one by one |
| `/login` | sign the worker in |
| `/stop` | stop the worker and save what it has done; Esc does the same |

When the worker's sandbox is refused a connection, chispa asks you at once.
Allowing it applies to that sandbox and address only, and the worker has to try
again. One lookup is allowed without asking, in crisol's sandboxes only:
`_http._tcp.gateway.docker.internal:443`, which `apt` makes about the sandbox's
own proxy.

Choose "Do not ask again" to keep an address blocked without more questions in
this project. Claude Code's optional telemetry, sent to Datadog, is treated like
that by default. All of them stay in `/connections`, where you can change your
mind.

chispa knows Claude's and Copilot's logins from sbx. Other workers keep theirs
inside each sandbox, so chispa lists them after a login or a task has worked
there.

To start with a task, or to use chispa in a script:

```sh
chispa run claude "Add a --json option to the list command"
chispa run --plain claude "Add a --json option to the list command"
```

The worker gets a clone of your last commit in a crisol sandbox, where it can do
anything without asking. When it ends, chispa saves its files as one commit on a
new branch, such as `chispa/add-a-json-option-3f9a1c`. Your own files and
current branch do not change. Review the branch before you run its code.

- Uncommitted changes, submodules and Git LFS files are not copied. Files that
  Git ignores are not brought back; chispa names them.
- If chispa is killed, the next task first saves the unfinished work as a
  `chispa/recovered-...` branch. Nothing is deleted before it is saved.
- After 30 minutes, chispa stops the worker and saves what it has done. Change
  this with `chispa run --timeout 1h`.
- Each project and worker has one sandbox, used again for the next task, so you
  sign in once. If a worker is not signed in, chispa shows the command to run.
- Sandboxes may lack your project's tools, such as Go. If a worker waits for a
  download, look for it in `/connections`.
- The clones, and a log of each worker's last task, are in
  `~/.local/state/chispa`.

## Without a sandbox

`chispa --no-sandbox`, `chispa run --no-sandbox ...` or `/nosandbox` runs the
worker directly on your computer, without crisol. **This is dangerous.** The
worker runs as you, so it can:

- read, change and delete any of your files, not only its copy of the project
- use your logins, such as SSH and cloud keys, GitHub and your browser
- send what it reads anywhere on the internet

A mistake is enough, or instructions hidden in a file or web page that it reads.
The full screen explains this and asks you first, shows you each request for
permission, and stays marked `NO SANDBOX`. With `--plain`, every request is
refused. But the agent and its settings decide what it asks about, so do not rely
on that as protection.

The agent must be installed on your computer. Claude also needs its adapter:
`npm install -g @agentclientprotocol/claude-agent-acp`.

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
go install ./cmd/chispa
```

## Release

Push a tag, such as `git tag -a v0.1.0 -m "chispa v0.1.0" && git push origin v0.1.0`.
The workflow publishes the release and updates `chispero-labs/homebrew-tap`, using
the secret `HOMEBREW_TAP_TOKEN`: a fine-grained token with *Contents: write* on the
tap only. Pre-releases, such as `v0.1.0-rc.1`, are not sent to the tap.

## License

[Apache License 2.0](LICENSE)
