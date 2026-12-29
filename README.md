# capataz

[![CI](https://github.com/chispero-labs/capataz/actions/workflows/ci.yml/badge.svg)](https://github.com/chispero-labs/capataz/actions/workflows/ci.yml)

Direct a crew of coding agents, using the subscriptions you already pay for and
local models.

A *capataz* is a foreman: it hands out the work and checks the result.

> Not usable yet. `capataz workers` lists the agents that crisol offers, and
> `capataz doctor` checks your setup, but capataz cannot hand out work.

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
