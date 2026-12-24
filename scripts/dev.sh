#!/bin/sh
# SPDX-License-Identifier: MPL-2.0
# Copyright (C) 2026 The Lemongrass Authors

# Builds the UI once into a snapshot directory and launches Electron from it, with no file watching.
# A snapshot is never touched after it is created, so editing ui/src, or running this again, cannot
# change an instance that is already running from an earlier one. When a kept snapshot was built from
# the same inputs it is launched again instead of building; `make dev FORCE=1` always builds.
set -u

KEEP=5
ui="$(cd "$(dirname "$0")/../ui" && pwd)"
snaps="$ui/.snapshot"
stage="$snaps/.staging"

# One hash over the names and contents of everything the build and the credits read. An input that is
# missing here launches a stale snapshot after it changes. Installed packages are covered by the lockfile
# npm writes into node_modules, so an edit made by hand in there needs FORCE=1.
fingerprint() (
	# git reads the paths below from the repository root, whatever the current directory is.
	cd "$ui/.." || exit 1
	kit=""
	if [ -n "${SANKASTEN_UI_SRC:-}" ]; then
		kit=$(cd ui && cd "$SANKASTEN_UI_SRC/src" && pwd) || exit 1
	fi
	files=$({
		find ui/src ui/resources ui/scripts ${kit:+"$kit"} -type f ! -name '*.test.ts'
		printf '%s\n' ui/package.json ui/electron.vite.config.ts ui/tsconfig.json ui/tsconfig.node.json \
			ui/tsconfig.web.json ui/node_modules/.package-lock.json go.mod go.sum \
			internal/psparse/LICENSE.PowerShell scripts/dev.sh
	} | LC_ALL=C sort)
	hashes=$(printf '%s\n' "$files" | git hash-object --no-filters --stdin-paths) || exit 1
	printf '%s\n' "$files" "$hashes" | git hash-object --stdin
)

mkdir -p "$snaps"

# Taken before the build, so an edit made while it runs makes the next run build again.
inputs=$(fingerprint) || inputs=""

if [ -n "$inputs" ] && [ -z "${FORCE:-}" ]; then
	for snap in $(ls -1 "$snaps" | sort -r); do
		if [ "$(cat "$snaps/$snap/inputs.hash" 2>/dev/null)" = "$inputs" ]; then
			echo "dev: nothing changed, launching snapshot $snap. make dev FORCE=1 builds a new one."
			exec "$ui/node_modules/.bin/electron" "$snaps/$snap"
		fi
	done
fi

rm -rf "$stage"

# The snapshot sits inside ui/ so node_modules (node-pty is native) still resolves by walking up.
# name and version come from ui/package.json so Electron keeps the same userData directory as before.
# The credits run in warn mode so a dependency with an unaccepted license never blocks a dev launch;
# the packaged build is where that fails.
if (cd "$ui" && npx electron-vite build --outDir "$stage/out") &&
	(cd "$ui" && npm run --silent licenses -- --out "$stage/out" --warn) &&
	node -e '
		const p = require(process.argv[1])
		process.stdout.write(JSON.stringify({ name: p.name, version: p.version, main: "./out/main/index.js" }))
	' "$ui/package.json" >"$stage/package.json" &&
	printf '%s\n' "$inputs" >"$stage/inputs.hash"; then
	target="$snaps/$(date +%Y%m%d-%H%M%S)"
	mv "$stage" "$target"
else
	rm -rf "$stage"
	target=$(ls -1d "$snaps"/[0-9]* 2>/dev/null | sort | tail -n 1)
	if [ -z "$target" ]; then
		echo "dev: the UI build failed and there is no earlier snapshot to launch." >&2
		exit 1
	fi
	echo "" >&2
	echo "==================================================================" >&2
	echo "dev: THE UI BUILD FAILED. Launching the last good snapshot instead:" >&2
	echo "     $target" >&2
	echo "     It does not contain your latest changes. Fix the error above and run make dev again." >&2
	echo "==================================================================" >&2
	echo "" >&2
fi

# Keep the newest snapshots, and never delete one a running instance was launched from.
ls -1d "$snaps"/[0-9]* | sort -r | awk -v keep="$KEEP" 'NR > keep' | while read -r old; do
	pgrep -f "$old" >/dev/null || rm -rf "$old"
done

exec "$ui/node_modules/.bin/electron" "$target"
