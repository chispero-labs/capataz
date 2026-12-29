# capataz

[![CI](https://github.com/chispero-labs/capataz/actions/workflows/ci.yml/badge.svg)](https://github.com/chispero-labs/capataz/actions/workflows/ci.yml)

Direct a crew of coding agents, using the subscriptions you already pay for and
local models.

A *capataz* is a foreman: it hands out the work and checks the result.

> Not usable yet. Only `capataz help` and `capataz version` exist.

## Plan

- One lead agent delegates tasks to workers, starting with one worker at a time.
- Workers are existing agents, such as Claude Code, Mistral Vibe, OpenCode and
  Lumo Code, each with its own login.
- Local models, such as those served by Ollama, run through OpenCode.
- One list of every agent and model you can use.
- Workers can run in [crisol](https://github.com/chispero-labs/crisol) sandboxes.

## Build

```sh
go install ./cmd/capataz
```

## License

[Apache License 2.0](LICENSE)
