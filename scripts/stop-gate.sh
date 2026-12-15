#!/usr/bin/env bash
# Claude Code Stop hook (#268): runs `make check` and blocks the turn while it
# is red. Exit 2 sends the message on stderr back to Claude, which must act
# on it before the turn can end.
#
# A green run records a fingerprint of the working tree (HEAD, the diff and the
# untracked files); a later stop with the same fingerprint skips the run, so a
# turn that changed nothing costs nothing.
#
# What the gate cannot fix from inside a turn it reports and lets the turn
# end (exit 0): a missing toolchain (go, gofmt, node, npm, make) or a project
# directory it cannot enter. A cold worktree's one-off setup (golangci-lint
# built into bin/, npm ci) is `make tools`, which the gate asks for rather
# than running it inside the hook's timeout. scripts/stopgate_test.go drives
# each branch.
set -uo pipefail

skip() {
	echo "stop-gate: $1; Stop gate skipped, make check did not run." >&2
	exit 0
}

cd "${CLAUDE_PROJECT_DIR:-$(dirname "$0")/..}" 2>/dev/null || skip "cannot enter the project directory ${CLAUDE_PROJECT_DIR:-}"
cat >/dev/null # the hook's JSON input; not needed

missing=()
for tool in go gofmt node npm make; do
	command -v "$tool" >/dev/null 2>&1 || missing+=("$tool")
done
[ "${#missing[@]}" -eq 0 ] || skip "toolchain missing: ${missing[*]}"

stamp_file="$(git rev-parse --git-path agregado-check-green 2>/dev/null)" || stamp_file=""
fingerprint="$({
	git rev-parse HEAD
	git diff HEAD
	git ls-files --others --exclude-standard -z | xargs -0 -r sha256sum
} 2>/dev/null | sha256sum | cut -d' ' -f1)"

if [ -n "$stamp_file" ] && [ -f "$stamp_file" ] && [ "$(cat "$stamp_file")" = "$fingerprint" ]; then
	exit 0
fi

if ! make -q tools >/dev/null 2>&1; then
	echo "stop-gate: the first-run setup is missing (golangci-lint in bin/, npm ci for n8n and email-worker). Run \`make tools\` (a few minutes, needs the network), then end the turn again." >&2
	exit 2
fi

log="$(mktemp)" || skip "cannot create a temporary file"
trap 'rm -f "$log"' EXIT
if make check >"$log" 2>&1; then
	[ -n "$stamp_file" ] && printf '%s\n' "$fingerprint" >"$stamp_file"
	exit 0
fi

{
	echo "make check is red. Fix it before ending the turn. Last 80 lines:"
	tail -n 80 "$log"
} >&2
exit 2
