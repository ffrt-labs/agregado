# shellcheck shell=bash
# The port rules of scripts/dev-safe.sh and scripts/e2e.sh (#262), sourced by
# both so they live in one place. scripts/ports_test.go tests them.

# The production Agregado's ports on the home server: its app and database.
production_ports=(8080 5432)

# port_in_use PORT: something accepts connections on 127.0.0.1:PORT.
port_in_use() { (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; }

# refuse_production_ports WHO VARS PORT...: exits 1 when a port is one of
# production_ports. VARS names the variables that pick other ports.
refuse_production_ports() {
	local who=$1 vars=$2 p prod
	shift 2
	for p in "$@"; do
		for prod in "${production_ports[@]}"; do
			if [ "$p" = "$prod" ]; then
				echo "$who: refusing port $p, the production Agregado's; pick another $vars" >&2
				exit 1
			fi
		done
	done
}

# refuse_taken_ports WHO VARS PORT...: exits 1 when something already
# listens on a port, rather than test, or seed, whatever holds it.
refuse_taken_ports() {
	local who=$1 vars=$2 p
	shift 2
	for p in "$@"; do
		if port_in_use "$p"; then
			echo "$who: port $p is taken; set $vars to free ones" >&2
			exit 1
		fi
	done
}
