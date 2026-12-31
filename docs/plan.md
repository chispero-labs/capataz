# Plan

What chispa will do, in the order it will be built. Each milestone is one
release that is useful by itself.

## Design

```
you ── lead agent (your own Claude Code, or another MCP client)
          │  MCP over stdio: list_workers, delegate, status, result, cancel
       chispa
          │  ACP over stdio
       crisol acp <agent> ── worker in its sandbox
```

- **The lead talks to chispa over MCP.** Any agent that supports MCP can lead,
  and chispa needs no model of its own.
- **chispa talks to workers over ACP.** `crisol acp <agent>` already serves
  Claude, Copilot, Kiro, Lumo, Mistral and OpenCode this way, so one client
  covers all of them.
- **crisol owns sandboxes and logins.** chispa never reads or stores a
  credential. Running a worker without crisol is possible, but only if you
  ask for it and accept the risks.
- **Workers do not touch your working copy.** They work in a separate clone, and
  you or the lead decide what to bring back. A clone, not a Git worktree: a
  worktree points to the main repository, which the sandbox cannot see.
- **Settings are read only from `~/.config/chispa`**, never from the project,
  because workers can write there. This is crisol's rule too.
- **Checks run in the worker's sandbox.** Tests written by a worker are
  untrusted code.

chispa uses `github.com/coder/acp-go-sdk`, `github.com/modelcontextprotocol/go-sdk`,
and Bubble Tea for the screen. To evaluate later: `github.com/BurntSushi/toml`.

## Milestones

### v0.1.0: one worker, by hand

- `chispa workers` lists the agents crisol offers.
- `chispa run <worker> "<task>"` runs one task in a separate clone, streams
  progress, and ends with the branch and a summary of the changes.
- `chispa` opens a full screen that shows the worker's text, commands, output
  and edits as they happen. Later tasks continue from the last result. It also
  lists sandboxes and blocked connections.
- `/mode` and `--mode` choose when workers ask for permission.
- `/keys` manages several API keys for each provider. `/usage` and `chispa usage`
  show what plans and keys have used, and each task ends with its estimated cost.
- `chispa doctor` checks Git, crisol and its version.
- Ctrl-C and a time limit stop the worker cleanly.

Done when: a real task completes with two different workers, and your working
copy is unchanged.

### v0.2.0: a lead that delegates

- `chispa mcp` serves the tools above, one worker at a time.
- `delegate` returns a task id at once, and the lead asks for the result, which waits
  50 seconds unless the lead chooses another time. MCP clients limit how long a
  call can take: Claude Code, for example, ends a call to a local server after 30
  minutes without progress.
- A task can start from the branch of an earlier one.
- `chispa setup claude` and `chispa setup opencode` register the server, after showing
  the change. With OpenCode, the lead can be a local model.
- Tasks and their logs are kept in `~/.local/state/chispa`.

Done when: Claude Code hands a task to a different agent and uses the result.

Built, and tested with fake workers. The real trial is still to do.

### v0.3.0: checking the work

- Check commands for each project, set in your own configuration.
- `result` includes the diff and the outcome of the checks.
- The lead can send a task back to the same worker session with corrections.
- [x] `chispa apply <task>` and `chispa discard <task>`. Built early, because they need
  only Git.

Needs from crisol: a way to run a command in an existing sandbox.

### v0.4.0: one list of agents and models

- `chispa workers` also lists models, including Ollama's through OpenCode.
- [x] Worker files tell the lead what each worker is good at, and choose its model and
  instructions. Built early, because the rest of v0.3.0 waits for crisol.
- [x] The full screen lists them in `/worker`.
- When a worker reaches its usage limit, the lead is told so it can choose
  another.

Needs from crisol: sandbox access to Ollama on the host, and a way to choose an API
key for one session.

### v0.5.0: several workers at once

- Parallel tasks, each in its own clone, with a limit on how many.

### v1.0.0

Commands, configuration and MCP tools are stable, macOS binaries are signed and
notarized, and at least two people other than the author use it.

## To settle before v0.1.0

1. **Subscription terms.** Confirm for each provider that its plan covers its own
   agent when another program starts it. If not, that worker needs an API key, and
   the README must say so. Claude is covered [below](#claude-subscriptions); the
   others are still to check.
2. **A second worker.** Only Claude has done real tasks so far.

### Decided

- **One folder and sandbox per project and worker**, refilled for every task. A
  new sandbox takes only about 5 seconds (measured on 2026-12-29 with crisol
  0.1.2 and the image already downloaded), but most workers would need a new
  login in each one. Tested with the real crisol: the sandbox sees the new files,
  and each result has only its own changes.
- **The sandbox is stopped before chispa fills or reads the folder**, so that
  nothing left running inside can change it meanwhile.
- **Git never reads the worker's repository on your computer**, because its
  settings can run commands. chispa compares the files with its own repository.
- **Permission requests are allowed in a sandbox,** unless you choose the `ask`
  mode. Without a sandbox, the user answers each of them, and plain text mode
  refuses them.
- **Costs are called estimates.** Agents calculate them from API prices, even when a
  plan covers the use. chispa adds them up only until it closes.
- **crisol keeps the choice between API keys**, in its configuration, which chispa
  does not edit.
- **A lead cannot weaken the sandbox.** The MCP tools have no option to run without
  one, to choose the mode or to allow a connection. Those stay with the user.
- **Worker files are Markdown with settings on top**, like the subagent files of Claude
  Code and OpenCode. There is no shared standard for them that names a provider and a
  model. Instructions about a project belong in its `AGENTS.md`, not in chispa.
- **A model that the agent does not offer stops the task**, because another one could
  cost more.
- **`chispa apply` is a merge without the commit.** You see the changes before they are in
  your history, and Git can undo them. Copying only the changes would conflict later,
  because the branch of a follow-up task contains the earlier one.
- **Unsaved work is rescued** before a folder is refilled: as a branch, or moved
  aside if that fails.
- **chispa calls sbx directly** to list and stop sandboxes and to answer blocked
  connections, so that the user needs one tool. Creating them stays with crisol.

### Claude subscriptions

Checked on 2026-12-29. This is our reading, not legal advice.

- **Usage:** the Agent SDK, `claude -p` and third-party apps
  [draw from the plan's limits](https://support.claude.com/en/articles/15036540-use-the-claude-agent-sdk-with-your-claude-plan)
  when you are signed in with your plan. A change to this was announced and then
  paused on 2026-06-15, "for now", so it can come back.
- **Allowed:** [the terms](https://code.claude.com/docs/en/legal-and-compliance)
  let you sign in to the unmodified Claude Code with your own subscription. Plan
  limits assume "ordinary, individual usage".
- **Not allowed:** third-party developers may not offer Claude.ai login in their
  applications, route requests through plan credentials on behalf of their users,
  or collect, store or intermediate those credentials. They should use API keys.
- **Unclear:** whether a local tool that starts your own signed-in Claude counts
  as routing requests on your behalf. Using the ACP adapter, instead of Claude
  Code itself, makes this less certain.

So chispa:

- never offers, reads, stores or forwards a Claude login; you sign in through
  Anthropic's own flow
- runs only for the person who is signed in, never as a shared or hosted service
- supports an API key for Claude workers from v0.1.0, so that it does not depend
  on the unclear part
- does not promise in its README that a Claude plan covers workers, until
  Anthropic confirms it

Ask Anthropic about the unclear part before v0.1.0, and read both pages again
before each minor release.

## Release cycle

Versions follow [Semantic Versioning](https://semver.org). Before 1.0, a minor
version may break things and a patch version may not.

| Release | When | Homebrew |
|---|---|---|
| `v0.N.0-rc.1` | the milestone is complete and needs a real trial | not published |
| `v0.N.0` | the candidate passed the trial | published |
| `v0.N.P` | a fix is ready; no need to wait for others | published |

1. Before a minor release, read the providers' subscription terms again.
2. Changes reach `main` through pull requests with CI passing. `main` is always
   releasable.
3. Run the *macOS* workflow by hand on `main`. It also runs on tags, but does not
   block the release.
4. Tag a candidate:
   `git tag -a v0.N.0-rc.1 -m "chispa v0.N.0-rc.1" && git push origin v0.N.0-rc.1`
5. Download it from the release page and try the milestone's "done when".
6. Tag `v0.N.0` in the same way. The workflow runs the tests, publishes the
   release and updates `chispero-labs/homebrew-tap`.
7. Check it: `brew update && brew upgrade chispa && chispa version`.

If a release is broken, fix it and release the next patch. Never move or reuse a
tag: Homebrew verifies checksums.

### Before the first release

- [x] Add the `HOMEBREW_TAP_TOKEN` secret to this repository: a fine-grained
      token with *Contents: write* on `homebrew-tap` only.
- [x] Protect `main` (require CI) and `v*` tags on GitHub.
- [ ] Tag `v0.1.0-rc.1`. It tests everything except the push to the tap.
- [ ] Add chispa to the table in the tap's README.
- [x] Add install instructions to the README.
- [ ] With v0.1.0, remove "no release yet" and the Go instructions from the README.
