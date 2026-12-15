#!/usr/bin/env bash
# Claude Code Stop hook (#268): runs `make check` and blocks the turn while it
# is red. Exit 2 sends the failure tail back to Claude, which must fix it
# before the turn can end.
#
# A green run records a fingerprint of the working tree (HEAD, the diff and the
# untracked files); a later stop with the same fingerprint skips the run, so a
# turn that changed nothing costs nothing.
set -uo pipefail

cd "${CLAUDE_PROJECT_DIR:-$(dirname "$0")/..}" || exit 0
cat >/dev/null # the hook's JSON input; not needed

stamp_file="$(git rev-parse --git-path agregado-check-green 2>/dev/null)" || stamp_file=""
fingerprint="$({
	git rev-parse HEAD
	git diff HEAD
	git ls-files --others --exclude-standard -z | xargs -0 -r sha256sum
} 2>/dev/null | sha256sum | cut -d' ' -f1)"

if [ -n "$stamp_file" ] && [ -f "$stamp_file" ] && [ "$(cat "$stamp_file")" = "$fingerprint" ]; then
	exit 0
fi

log="$(mktemp)"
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
