VERSION := $(shell node -p "require('./ui/package.json').version")
DIST := dist
BIN_DIR := $(HOME)/.local/bin
D_BIN_DIR := $(HOME)/.lemongrass/bin
LDFLAGS := -ldflags "-X github.com/faizalv/lemongrass/cmd/lgrass/version.Version=$(VERSION)"
BINARIES := lgrass lgrassd lgrassconf
# lgrassroot is the Linux root helper run through pkexec, so only the Linux packages carry it.
LINUX_BINARIES := $(BINARIES) lgrassroot

.PHONY: build-linux build-rpm build-mac build-windows dist dist-linux dist-darwin dist-windows dev install verify clean license license-check docs-sync docs-demos

dist: dist-linux dist-darwin dist-windows

# Every binary for each target arch, written to dist/<os>-<arch>/ where ui/electron-builder.yml reads them. The old output of that os is removed first so a stale binary is never bundled. Builds other than macOS are x64 only.
dist-linux:
	rm -rf $(DIST)/linux-amd64 $(DIST)/linux-arm64
	mkdir -p $(DIST)/linux-amd64
	for bin in $(LINUX_BINARIES); do \
		GOOS=linux GOARCH=amd64 go build $(LDFLAGS) -o $(DIST)/linux-amd64/$$bin ./cmd/$$bin || exit 1; \
	done

dist-darwin:
	rm -rf $(DIST)/darwin-amd64 $(DIST)/darwin-arm64
	mkdir -p $(DIST)/darwin-amd64 $(DIST)/darwin-arm64
	for bin in $(BINARIES); do \
		GOOS=darwin GOARCH=amd64 go build $(LDFLAGS) -o $(DIST)/darwin-amd64/$$bin ./cmd/$$bin || exit 1; \
		GOOS=darwin GOARCH=arm64 go build $(LDFLAGS) -o $(DIST)/darwin-arm64/$$bin ./cmd/$$bin || exit 1; \
	done

# lgrassconf is linked as a GUI program so its logon task opens no console window; it attaches to the parent's console
# when run from a terminal (cmd/lgrassconf/console_windows.go). lgrass and lgrassd stay console programs.
dist-windows:
	rm -rf $(DIST)/windows-amd64
	mkdir -p $(DIST)/windows-amd64
	for bin in lgrass lgrassd; do \
		GOOS=windows GOARCH=amd64 go build $(LDFLAGS) -o $(DIST)/windows-amd64/$$bin.exe ./cmd/$$bin || exit 1; \
	done
	GOOS=windows GOARCH=amd64 go build -ldflags "-X github.com/faizalv/lemongrass/cmd/lgrass/version.Version=$(VERSION) -H=windowsgui" -o $(DIST)/windows-amd64/lgrassconf.exe ./cmd/lgrassconf

build-linux: dist-linux
	npm --prefix ui run build:linux

build-rpm: dist-linux
	npm --prefix ui run build:rpm

build-mac: dist-darwin
	npm --prefix ui run build:mac

# The per-user NSIS setup.exe, built on Linux. The node-pty package already carries its win32-x64 prebuilds, so nothing
# native is compiled for it. electron-builder runs the installer once under the system wine to extract the uninstaller,
# so wine with 32-bit support must be installed; the exe's icon and version are written without it.
build-windows: dist-windows
	npm --prefix ui run build:win

# Host-arch build for local dev iteration. lgrass goes to ~/.local/bin, lgrassd to ~/.lemongrass/bin, and lgrassconf beside lgrass with its service unit registered. Every binary is built beside its destination first and only renamed into place once all of them built, so a failed install leaves the previous set untouched and `make dev` keeps running on it. A running executable cannot be overwritten in place, which the rename also avoids.
install:
	mkdir -p $(BIN_DIR) $(D_BIN_DIR)
	@if ! { go build $(LDFLAGS) -o $(BIN_DIR)/lgrassconf.new ./cmd/lgrassconf \
		&& go build $(LDFLAGS) -o $(BIN_DIR)/lgrass.new ./cmd/lgrass \
		&& go build $(LDFLAGS) -o $(D_BIN_DIR)/lgrassd.new ./cmd/lgrassd; }; then \
		rm -f $(BIN_DIR)/lgrassconf.new $(BIN_DIR)/lgrass.new $(D_BIN_DIR)/lgrassd.new; \
		echo >&2; \
		echo "==================================================================" >&2; \
		echo "make install FAILED. Nothing was installed." >&2; \
		echo "The previous stable lgrass, lgrassd and lgrassconf are still in place." >&2; \
		echo "You can run make dev as it is and it will use them." >&2; \
		echo "==================================================================" >&2; \
		exit 1; \
	fi
	mv -f $(BIN_DIR)/lgrassconf.new $(BIN_DIR)/lgrassconf
	mv -f $(BIN_DIR)/lgrass.new $(BIN_DIR)/lgrass
	mv -f $(D_BIN_DIR)/lgrassd.new $(D_BIN_DIR)/lgrassd
	$(BIN_DIR)/lgrassconf install

# Builds the UI once and launches it from its own snapshot, with no hot reload and nothing installed, so editing the source never reaches a running instance. It uses the binaries `make install` last installed.
dev:
	./scripts/dev.sh

# Compiles everything and discards the output, since a plain `go build` of a single main package writes its binary into the source directory.
# The Windows check runs here on Linux so a Unix-only change fails at once; vet also compiles the test files.
verify:
	go build -a -o /dev/null ./...
	GOOS=windows GOARCH=amd64 go build -a -o /dev/null ./...
	GOOS=windows GOARCH=amd64 go vet ./...

license:
	./scripts/license-headers.sh

license-check:
	./scripts/license-headers.sh --check

docs-sync:
	node docs/scripts/sync-readme.mjs

docs-demos:
	cd ui && node demo/run-all.mjs

clean:
	rm -rf $(DIST) ui/out ui/dist
	rm -f $(BINARIES) $(addsuffix .exe,$(BINARIES))
