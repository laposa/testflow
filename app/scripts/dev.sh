#!/usr/bin/env bash
# make dev: run the server like `make run`, and rebuild and restart it when
# a Go file, an embedded file or go.mod/go.sum changes, appears or goes away.
# No tools beyond bash and find: it compares the files' modification times
# once a second.
#
# A build that fails leaves the running server alone; fix the code and save
# again. With STATIC_DIR set (as in .env.example) the server reads
# internal/web/static from disk, so edits there need only a browser reload
# and do not restart it.
#
# Environment: GO (the go command, maybe wrapped in docker by the Makefile),
# LDFLAGS, and the settings from .env, which the Makefile has exported.
set -u

GO=${GO:-go}
BIN=bin/testflow-dev
WATCH=(cmd internal go.mod go.sum)
pid=
seen=

mkdir -p bin

stop() {
	[ -n "$pid" ] || return 0
	kill "$pid" 2>/dev/null
	# Wait for the graceful shutdown, so the port is free for the next one.
	wait "$pid" 2>/dev/null
	pid=
}

build() {
	seen=$(fingerprint)
	echo "dev: building…"
	# shellcheck disable=SC2086 # GO may be a docker command with arguments.
	CGO_ENABLED=0 $GO build -ldflags "${LDFLAGS:-}" -o "$BIN.new" ./cmd/testflow
}

start() {
	mv "$BIN.new" "$BIN"
	"./$BIN" serve -migrate &
	pid=$!
	echo "dev: server running (pid $pid); watching for changes"
}

# The watched files with their modification times, as one checksum. Static
# files are skipped when the server serves them from disk; tests and editor
# temporary files do not change the server.
fingerprint() {
	local skip=()
	[ -n "${STATIC_DIR:-}" ] && skip=(-path "${STATIC_DIR%/}" -prune -o)
	find "${WATCH[@]}" "${skip[@]}" -type f ! -name '*_test.go' ! -name '*~' ! -name '.*' \
		-printf '%T@ %p\n' | sort | cksum
}

changed() { [ "$(fingerprint)" != "$seen" ]; }

trap 'stop; exit 0' INT TERM

if build; then
	start
else
	echo "dev: build failed; waiting for a change"
fi

while sleep 1; do
	# The server stopped on its own (crash, port taken): say so once.
	if [ -n "$pid" ] && ! kill -0 "$pid" 2>/dev/null; then
		wait "$pid" 2>/dev/null
		echo "dev: server exited with status $?; waiting for a change"
		pid=
	fi
	changed || continue
	if build; then
		stop
		start
	else
		echo "dev: build failed; the previous server keeps running"
	fi
done
