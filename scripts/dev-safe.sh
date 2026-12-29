#!/usr/bin/env bash
# make dev-safe (#272): boots Agregado offline from a fresh worktree, with no
# .env and no real credentials. Starts docker-compose.dev.yml's database,
# migrates it, runs the app on the fake model provider and seeds it, then
# keeps the app in the foreground until Ctrl-C. The database stays up for the
# next run; `make dev-safe-down` removes it.
#
# A fake Karakeep (cmd/fake-karakeep) runs beside it, so there is an Evening
# Set to look at.
#
# Overrides: DEV_SAFE_HTTP_PORT (default 8080), DEV_SAFE_DB_PORT (default
# 5432), DEV_SAFE_KARAKEEP_PORT (default 18092), DEV_SAFE_PROJECT (the
# compose project, default agregado-dev-safe).
set -euo pipefail

cd "$(dirname "$0")/.."

http_port="${DEV_SAFE_HTTP_PORT:-8080}"
db_port="${DEV_SAFE_DB_PORT:-5432}"
karakeep_port="${DEV_SAFE_KARAKEEP_PORT:-18092}"
project="${DEV_SAFE_PROJECT:-agregado-dev-safe}"

# Every variable Agregado and the seed read, so nothing from an exported
# .env survives (see dev-safe.env).
set -a
# shellcheck source=../dev-safe.env
. ./dev-safe.env
set +a
export HTTP_PORT="$http_port" DATABASE_PORT="$db_port" DEV_SAFE_DB_PORT="$db_port"
export PUBLIC_BASE_URL="http://localhost:$http_port" SEED_BASE_URL="http://localhost:$http_port"

# dev-safe.env has Karakeep blank; this is the fake one started below.
export KARAKEEP_ADDRESS="http://127.0.0.1:$karakeep_port" KARAKEEP_API_KEY=fake

# shellcheck source=lib/ports.sh
. scripts/lib/ports.sh
compose=(docker compose -f docker-compose.dev.yml -p "$project")

# Something else on the app's port would get the seed's posts, and something
# else on the database port (production's Postgres on the home server) would
# be migrated, so refuse both. The database port may be held by this
# project's own database, left up by an earlier run.
refuse_taken_ports dev-safe DEV_SAFE_HTTP_PORT "$http_port"
refuse_taken_ports dev-safe DEV_SAFE_KARAKEEP_PORT "$karakeep_port"
own_db="$("${compose[@]}" port db 5432 2>/dev/null || true)"
if ! grep -q ":$db_port\$" <<<"$own_db"; then
	refuse_taken_ports dev-safe DEV_SAFE_DB_PORT "$db_port"
fi

echo "dev-safe: starting the database (compose project $project, port $db_port)"
"${compose[@]}" up -d --wait db
echo "dev-safe: migrating"
"${compose[@]}" run --rm migrate

go build -o bin/agregado-dev-safe ./cmd/agregado
go build -o bin/fake-karakeep ./cmd/fake-karakeep
bin/fake-karakeep -listen "127.0.0.1:$karakeep_port" &
karakeep=$!
trap 'kill "$karakeep" 2>/dev/null || true' EXIT INT TERM
# Every HTTP client on Go's default proxy rules sends a non-loopback
# request to a closed local port instead of the internet, with no DNS lookup
# (internal/ingestion/fetch's proxy test). The seed keeps real URLs, so a
# Write-up's fetch of a seeded Article relies on this to stay on the machine.
HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9 NO_PROXY=localhost,127.0.0.1,::1 \
	bin/agregado-dev-safe &
app=$!
trap 'kill "$app" "$karakeep" 2>/dev/null || true; wait "$app" 2>/dev/null || true' EXIT INT TERM

for _ in $(seq 60); do
	if ! kill -0 "$app" 2>/dev/null; then
		echo "dev-safe: agregado exited during boot" >&2
		exit 1
	fi
	if port_in_use "$http_port"; then break; fi
	sleep 1
done
port_in_use "$http_port" || { echo "dev-safe: agregado did not listen on $http_port within 60s" >&2; exit 1; }

echo "dev-safe: seeding"
go run ./cmd/seed

echo "dev-safe: Agregado on the fake provider at http://localhost:$http_port (Ctrl-C stops it; make dev-safe-down removes the database)"
wait "$app"
