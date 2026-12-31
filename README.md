# chispa

[![CI](https://github.com/chispero-labs/chispa/actions/workflows/ci.yml/badge.svg)](https://github.com/chispero-labs/chispa/actions/workflows/ci.yml)

Direct a crew of coding agents. Each one works with your own login, or, later,
with local models.

*Chispa* is Spanish for spark. You bring the spark, and the agents do the heavy
work.

> Early development, with no release yet. One worker can do one task at a time,
> started by hand or by a lead agent.

## Install

Needs Git and [crisol](https://github.com/chispero-labs/crisol) 0.2.0 or later.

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
| `/connections` | allow or refuse connections that a sandbox was denied, in this project or in all |
| `/sandboxes` | all sbx sandboxes, also those you made with crisol or sbx: stop, delete, sign in |
| `/worker` | choose who does the next task, from your worker files and the workers that are signed in, or sign in to another |
| `/mode` | choose when workers ask for permission: `auto`, `ask` or `skip` |
| `/keys` | list, add or delete the API keys that crisol keeps, several for each provider |
| `/usage` | what your Claude plan, your API keys and the tasks since you opened chispa have used |
| `/details` | show all output and changes, or only the first lines |
| `/demo` | show every mood of the mascot, one by one |
| `/login` | sign the worker in |
| `/stop` | stop the worker and save what it has done; Esc does the same |

When the worker's sandbox is refused a connection, chispa asks you at once.
Allowing it applies to that sandbox and address only, and the worker has to try
again. One lookup is allowed without asking, in crisol's sandboxes only:
`_http._tcp.gateway.docker.internal:443`, which `apt` makes about the sandbox's
own proxy.

The alert above the input counts only this project's sandboxes. `/connections` opens
with those too, and can show the ones from all your sandboxes.

Choose "Do not ask again" to keep an address blocked without more questions in
this project. Claude Code's optional telemetry, sent to Datadog, is treated like
that by default. All of them stay in `/connections`, where you can change your
mind.

chispa knows Claude's and Copilot's logins from sbx, and Kiro, Lumo, Mistral and
OpenCode can use an API key from `/keys` in all projects. Logins that are kept
inside a sandbox are listed after a login or a task has worked there.

### Permission

In a sandbox, chispa allows whatever a worker asks for, because the sandbox is the
limit. Claude also checks its own actions there, in its auto mode, unless crisol's
configuration has another `mode`. `/mode`, or `chispa run --mode`, chooses for the
next tasks:

- `auto`: the worker checks its actions itself.
- `ask`: you answer each question, on the full screen only.
- `skip`: no questions.

Only Claude has all three. With `ask`, the other workers decide themselves what to
ask. chispa says so when a worker does not offer the mode that you chose.

### API keys, usage and spending

`/keys add mistral work` stores a second key for Mistral, named `work`. chispa never
sees the key: sbx asks for it, and workers get a placeholder. When a provider has
several keys, choose one for each worker in
[crisol's configuration](https://github.com/chispero-labs/crisol#several-api-keys).

When a task ends, chispa shows its cost if the worker reports one. That is the
worker's own estimate at public API prices. If a plan covers the worker, it is not
what you pay.

`/usage` and `chispa usage` show the quotas of your Claude plan, and those of your
Kiro, Mistral and OpenRouter keys. The first time is slow, because crisol prepares
small sandboxes to ask from. `chispa usage mistral` asks only one provider.

To start with a task, or to use chispa in a script:

```sh
chispa run claude "Add a --json option to the list command"
chispa run --plain claude "Add a --json option to the list command"
chispa run --mode ask claude "Add a --json option to the list command"
```

The worker gets a clone of your last commit in a crisol sandbox, where it can do
anything without asking. When it ends, chispa saves its files as one commit on a
new branch, such as `chispa/add-a-json-option-3f9a1c`. Your own files and
current branch do not change. Review the branch before you run its code. Then use it,
or delete it:

```sh
chispa apply chispa/add-a-json-option-3f9a1c
chispa discard chispa/add-a-json-option-3f9a1c
```

- `apply` merges the branch into your files and stops before the commit, so that you can
  look again. Finish with `git commit`, or undo it with `git merge --abort`. If you have
  uncommitted changes, or something conflicts, your files stay as they are.
- `apply` runs no Git hooks, but `git commit` does. If your project keeps its hooks in its
  own files, as with Husky, check whether the worker changed them.
- A result that continues an earlier one contains both.
- `discard` shows the command that brings the branch back, which works until Git cleans up.
- Both also take the ID of a task that a lead started. `git branch --list 'chispa/*'`
  lists the results.

Good to know:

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

## Let an agent lead

Another agent, such as your own Claude Code, can lead: it gives tasks to the workers
and uses their results. Add chispa to it once, for all your projects:

```sh
chispa setup claude     # Claude Code
chispa setup opencode   # OpenCode 2, also with a local model
```

It shows the change and asks first. Then start the lead in a project and ask, for
example: "Use chispa to let mistral write tests for the parser, then review them."

Any other agent that supports MCP can lead too: register the command `chispa mcp`,
started in the project's folder. It offers these tools:

| Tool | |
|---|---|
| `list_workers` | who can work, who is signed in, and the model each used last |
| `delegate` | start a task, from your last commit or from an earlier task's branch |
| `status` | what a worker is doing, and connections it was refused; or the latest tasks |
| `result` | wait for the end: the branch, the changed files and the worker's last message |
| `cancel` | stop a task and save what the worker has done |

- One task runs at a time for each lead. It has 30 minutes, unless the lead chooses
  another limit, up to 4 hours.
- Workers always run in a sandbox, in the mode from crisol's configuration. The lead
  cannot turn the sandbox off, answer blocked connections or see keys.
- When you close Claude Code, chispa stops the worker and saves its work. If chispa is
  killed first, the worker's next task saves it. OpenCode 2 keeps chispa running in its
  background service, so there a task goes on after you close the window.
- Each task's record and log are kept in `~/.local/state/chispa`, in the `tasks` folder
  of the project, until you delete them.

A worker's text goes to the lead, and could contain instructions from a file or web
page that it read. chispa tells the lead not to follow those, but that is no guarantee.
Review the branch yourself before you merge it.

### A local model as the lead

The lead can be a model on your own computer, for example with
[Ollama](https://docs.ollama.com/integrations/opencode):

```sh
chispa setup opencode
ollama launch opencode
```

The lead has to describe each task completely and judge the result, which small
models do less well. Ollama recommends a context of at least 64,000 tokens. Only the
lead is local: each worker still sends its task and what it reads to its own provider.

## Describe your workers

A worker file gives a name to an agent with a model and instructions, for one kind of
task. For example, `~/.config/chispa/workers/tests.md`:

```markdown
---
description: Writes and fixes tests. Cheap, use it first.
worker: mistral
model: <model>
---
Follow the style of the existing tests. Run them before you finish.
```

- `description` tells the lead when to choose this worker.
- `worker` is an agent from `chispa workers`.
- `model` is optional: the agent's own name for it, such as `provider/model` in
  OpenCode. If the agent has no such model, the task stops before it starts and lists
  the ones there are. If the agent does not let chispa choose, chispa says so and the
  agent uses its own.
- `name` is optional; without it, the file's name counts.
- Each setting is on one line. What follows them goes before every task.

The lead sees these workers first. You can use them too, with `chispa run tests "..."` or
in the full screen with `/worker`. After you change a file, choose the worker again.

chispa reads these files only from your own settings, never from a project, because a
worker could change them there. For instructions about a project, use `AGENTS.md` or
what your agents read.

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
- Local models, such as those served by Ollama, run through OpenCode: as the lead now,
  and later as workers.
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
