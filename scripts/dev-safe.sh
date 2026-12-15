#!/usr/bin/env bash
# make dev-safe (#272): boots Agregado offline from a fresh worktree, with no
# .env and no real credentials. Starts docker-compose.dev.yml's database,
# migrates it, runs the app on the fake model provider and seeds it, then
# keeps the app in the foreground until Ctrl-C. The database stays up for the
# next run; `make dev-safe-down` removes it.
#
# Overrides: DEV_SAFE_HTTP_PORT (default 8080), DEV_SAFE_DB_PORT (default
# 5432), DEV_SAFE_PROJECT (the compose project, default agregado-dev-safe).
set -euo pipefail

cd "$(dirname "$0")/.."

http_port="${DEV_SAFE_HTTP_PORT:-8080}"
db_port="${DEV_SAFE_DB_PORT:-5432}"
project="${DEV_SAFE_PROJECT:-agregado-dev-safe}"

# Every variable Agregado and the seed read, so nothing from an exported
# .env survives (see dev-safe.env).
set -a
# shellcheck source=../dev-safe.env
. ./dev-safe.env
set +a
export HTTP_PORT="$http_port" DATABASE_PORT="$db_port" DEV_SAFE_DB_PORT="$db_port"
export PUBLIC_BASE_URL="http://localhost:$http_port" SEED_BASE_URL="http://localhost:$http_port"

in_use() { (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; }

# Something else on the app's port would get the seed's posts, so refuse
# rather than seed it.
if in_use "$http_port"; then
	echo "dev-safe: port $http_port is taken; set DEV_SAFE_HTTP_PORT to a free one" >&2
	exit 1
fi

compose=(docker compose -f docker-compose.dev.yml -p "$project")
echo "dev-safe: starting the database (compose project $project, port $db_port)"
"${compose[@]}" up -d --wait db
echo "dev-safe: migrating"
"${compose[@]}" run --rm migrate

go build -o bin/agregado-dev-safe ./cmd/agregado
# Every HTTP client on Go's default proxy rules sends a non-loopback
# request to a closed local port instead of the internet, with no DNS lookup
# (internal/ingestion/fetch's proxy test). The seed keeps real URLs, so a
# Write-up's fetch of a seeded Article relies on this to stay on the machine.
HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9 NO_PROXY=localhost,127.0.0.1,::1 \
	bin/agregado-dev-safe &
app=$!
trap 'kill "$app" 2>/dev/null || true; wait "$app" 2>/dev/null || true' EXIT INT TERM

for _ in $(seq 60); do
	if ! kill -0 "$app" 2>/dev/null; then
		echo "dev-safe: agregado exited during boot" >&2
		exit 1
	fi
	if in_use "$http_port"; then break; fi
	sleep 1
done
in_use "$http_port" || { echo "dev-safe: agregado did not listen on $http_port within 60s" >&2; exit 1; }

echo "dev-safe: seeding"
go run ./cmd/seed

echo "dev-safe: Agregado on the fake provider at http://localhost:$http_port (Ctrl-C stops it; make dev-safe-down removes the database)"
wait "$app"
