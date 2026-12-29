#!/usr/bin/env bash
# Measures how long crisol takes to prepare a worker in a fresh clone, to decide
# whether cedalion should reuse clones (see docs/plan.md).
#
# Usage: scripts/measure-crisol.sh [agent] [repository folder]
#
# Run it on your computer, not in a sandbox. It creates two clones and two
# sandboxes, and deletes them at the end. It does not sign in or use a model.
set -euo pipefail

agent=${1:-claude}
repo=$(git -C "${2:-.}" rev-parse --show-toplevel)
command -v crisol >/dev/null || { echo "crisol is not installed" >&2; exit 1; }

state=${XDG_STATE_HOME:-$HOME/.local/state}/cedalion
mkdir -p "$state"
work=$(mktemp -d "$state/measure.XXXXXX")
log=$work/log
acp_pid=
created=()

cleanup() {
  status=$?
  trap - EXIT
  [ -z "$acp_pid" ] || kill "$acp_pid" 2>/dev/null || true
  # Remove sandboxes first: crisol finds them by their folder.
  for dir in ${created[@]+"${created[@]}"}; do
    if ! crisol rm --yes "$agent" "$dir" >>"$log" 2>&1; then
      echo "Could not remove the sandbox for $dir. Look for it in: crisol ls" >&2
      status=1
    fi
  done
  if [ "$status" -eq 0 ]; then
    rm -rf "$work"
  else
    echo "Something failed. Clones and log kept in $work" >&2
    tail -n 15 "$log" >&2 || true
  fi
  exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

measure() { # label, command...
  local label=$1 start=$SECONDS
  shift
  "$@" >>"$log" 2>&1
  printf '%-44s %4ds\n' "$label" "$((SECONDS - start))"
}

# Starts the worker as cedalion will, and waits for its first ACP reply.
acp_reply() {
  local dir=$1 waited=0
  mkfifo "$work/in"
  crisol acp "$agent" --project "$dir" <"$work/in" >"$work/out" &
  acp_pid=$!
  exec 3>"$work/in"
  echo '{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":1,"clientCapabilities":{}}}' >&3
  until grep -q '"id":0' "$work/out"; do
    if ! kill -0 "$acp_pid" 2>/dev/null || [ "$waited" -ge 600 ]; then
      echo "no ACP reply from $agent"
      return 1
    fi
    sleep 0.1
    waited=$((waited + 1))
  done
  exec 3>&-
}

echo "Measuring $agent with $(crisol version) on a clone of $repo"
measure "clone" git clone --quiet --no-hardlinks "$repo" "$work/one"
git clone --quiet --no-hardlinks "$repo" "$work/two"

created+=("$work/one")
measure "new sandbox (may download the image)" crisol setup "$agent" "$work/one"
created+=("$work/two")
measure "new sandbox, image already there" crisol setup "$agent" "$work/two"
measure "same clone again, sandbox running" crisol setup "$agent" "$work/two"
measure "first ACP reply, sandbox running" acp_reply "$work/two"
wait "$acp_pid" || true
acp_pid=
crisol stop "$agent" "$work/two" >>"$log" 2>&1
measure "same clone again, sandbox stopped" crisol setup "$agent" "$work/two"
echo "Cleaning up"
