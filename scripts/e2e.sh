#!/usr/bin/env bash
# make e2e (#274): boots the dev-safe stack (scripts/dev-safe.sh) on its own
# compose project and ports, waits for the seed, runs the Playwright smoke
# tests and the offline pipeline test (#275) in e2e/ against it, then tears
# the stack and its database down.
# Needs Docker, Go and Node; no .env and no credentials.
#
# Its defaults stay clear of a real Agregado on the same host (8080, 5432)
# and of a `make dev-safe` beside it: E2E_HTTP_PORT (default 18080),
# E2E_DB_PORT (default 15432), E2E_PROJECT (default agregado-e2e). It refuses
# a port that is already taken rather than test, or seed, whatever holds it.
# Extra arguments go to `playwright test`, e.g. `make e2e ARGS=--headed`.
set -euo pipefail

cd "$(dirname "$0")/.."

http_port="${E2E_HTTP_PORT:-18080}"
db_port="${E2E_DB_PORT:-15432}"
project="${E2E_PROJECT:-agregado-e2e}"

for p in "$http_port" "$db_port"; do
	case "$p" in 8080 | 5432)
		echo "e2e: refusing port $p, the production Agregado's; pick another E2E_HTTP_PORT / E2E_DB_PORT" >&2
		exit 1
		;;
	esac
done
if [ "$project" = agregado ] || [ "$project" = agregado-dev-safe ]; then
	echo "e2e: refusing compose project $project; E2E_PROJECT must be a throwaway one" >&2
	exit 1
fi

compose=(docker compose -f docker-compose.dev.yml -p "$project")
# A run that was killed may have left its own database behind; it is
# throwaway, so clear it before checking that the ports are free.
"${compose[@]}" down -v --remove-orphans >/dev/null 2>&1 || true

in_use() { (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; }
for p in "$http_port" "$db_port"; do
	if in_use "$p"; then
		echo "e2e: port $p is taken; set E2E_HTTP_PORT / E2E_DB_PORT to free ones" >&2
		exit 1
	fi
done

# Install the pinned Playwright, and its Chromium only when it is missing.
[ -d e2e/node_modules ] || (cd e2e && npm ci --no-audit --no-fund)
(cd e2e && npx playwright install chromium --only-shell >/dev/null)

log="$(mktemp "${TMPDIR:-/tmp}/agregado-e2e.XXXXXX")"
DEV_SAFE_HTTP_PORT="$http_port" DEV_SAFE_DB_PORT="$db_port" DEV_SAFE_PROJECT="$project" \
	scripts/dev-safe.sh >"$log" 2>&1 &
stack=$!
cleanup() {
	kill "$stack" 2>/dev/null || true
	wait "$stack" 2>/dev/null || true
	"${compose[@]}" down -v --remove-orphans >/dev/null 2>&1 || true
	rm -f "$log"
}
trap cleanup EXIT INT TERM

echo "e2e: booting dev-safe (project $project, http $http_port, db $db_port)"
ready=""
for _ in $(seq 300); do
	if grep -q "^dev-safe: Agregado on the fake provider" "$log"; then
		ready=1
		break
	fi
	if ! kill -0 "$stack" 2>/dev/null; then break; fi
	sleep 1
done
if [ -z "$ready" ]; then
	echo "e2e: dev-safe did not come up; its log:" >&2
	cat "$log" >&2
	exit 1
fi

# The Digest email from fixtures, for its aria snapshot.
preview="$(mktemp "${TMPDIR:-/tmp}/agregado-digest-preview.XXXXXX")"
go run ./cmd/digest-preview >"$preview"

# The pipeline test (#275) posts to the private endpoints as n8n does, with
# the dev-safe app's shared secret.
secret="$(sed -n 's/^ENRICHMENT_SECRET=//p' dev-safe.env)"

echo "e2e: running Playwright against http://localhost:$http_port"
status=0
(cd e2e && E2E_BASE_URL="http://localhost:$http_port" E2E_DIGEST_PREVIEW="$preview" E2E_ENRICHMENT_SECRET="$secret" \
	npx playwright test --trace off "$@") || status=$?
rm -f "$preview"
exit "$status"
