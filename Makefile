.PHONY: build install uninstall test test-neovim dist clean FORCE

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
PREFIX ?= $(HOME)/.local
LIBDIR = $(PREFIX)/lib/trailmix
# Space-separated macOS architectures; dist builds a universal binary.
ARCHS ?= $(shell uname -m)

CAPTURE_APP = bin/TrailMixCapture.app
CAPTURE = $(CAPTURE_APP)/Contents/MacOS/trailmix-capture
DIST = dist/trailmix-$(VERSION)-darwin-universal
goarch = $(if $(filter x86_64,$(1)),amd64,$(1))

build: bin/trailmix $(CAPTURE)

bin/trailmix: FORCE
	mkdir -p bin .build
	$(foreach a,$(ARCHS),GOOS=darwin GOARCH=$(call goarch,$(a)) CGO_ENABLED=0 go build -trimpath -ldflags '-s -w -X main.version=$(VERSION)' -o .build/trailmix-$(a) ./cmd/trailmix &&) true
	lipo -create $(ARCHS:%=.build/trailmix-%) -output $@

# The helper records the ARCHS and VERSION it was built with, and rebuilds when
# they differ instead of leaving a stale architecture or version beside the
# CLI. Compared at parse time: mtimes cannot express a configuration change.
HELPER_CONFIG = $(ARCHS) $(VERSION)
ifneq ($(HELPER_CONFIG),$(shell cat .build/helper-config 2>/dev/null))
.PHONY: $(CAPTURE)
endif

# The CLI finds the helper beside its resolved executable path.
$(CAPTURE): native/Capture.swift native/Info.plist
	rm -rf $(CAPTURE_APP)
	mkdir -p $(CAPTURE_APP)/Contents/MacOS .build/swift-cache
	cp native/Info.plist $(CAPTURE_APP)/Contents/Info.plist
	plutil -replace CFBundleShortVersionString -string '$(VERSION)' $(CAPTURE_APP)/Contents/Info.plist
	$(foreach a,$(ARCHS),xcrun swiftc -swift-version 6 -O -parse-as-library -target $(a)-apple-macosx15.0 -module-cache-path .build/swift-cache native/Capture.swift -o .build/trailmix-capture-$(a) &&) true
	lipo -create $(ARCHS:%=.build/trailmix-capture-%) -output $@
	codesign --force --sign - $(CAPTURE_APP)
	echo '$(HELPER_CONFIG)' > .build/helper-config

# Optional source build only. Link the existing Go observer into AppKit.
MENU_APP = bin/TrailMixMenu.app
.PHONY: menu test-menu
menu: bin/trailmix
	rm -rf $(MENU_APP)
	mkdir -p $(MENU_APP)/Contents/MacOS .build/swift-cache
	set -e; plist=$(MENU_APP)/Contents/Info.plist; \
		plutil -create xml1 $$plist; \
		plutil -insert CFBundleExecutable -string trailmix-menu $$plist; \
		plutil -insert CFBundleIdentifier -string com.trailmix.menu $$plist; \
		plutil -insert CFBundleName -string 'TrailMix Menu' $$plist; \
		plutil -insert CFBundlePackageType -string APPL $$plist; \
		plutil -insert CFBundleVersion -string 1 $$plist; \
		plutil -insert LSMinimumSystemVersion -string 15.0 $$plist; \
		plutil -insert LSUIElement -bool YES $$plist
	set -e; for arch in $(ARCHS); do \
		goarch=$$arch; if [ $$arch = x86_64 ]; then goarch=amd64; fi; \
		GOOS=darwin GOARCH=$$goarch CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=15.0 go build -trimpath -buildmode=c-archive -o .build/trailmix-menu-$$arch.a ./cmd/menu; \
		xcrun swiftc -swift-version 6 -O -parse-as-library -target $$arch-apple-macosx15.0 -module-cache-path .build/swift-cache -import-objc-header .build/trailmix-menu-$$arch.h native/MenuModel.swift native/Menu.swift .build/trailmix-menu-$$arch.a -framework Security -o .build/trailmix-menu-$$arch; \
	done
	lipo -create $(ARCHS:%=.build/trailmix-menu-%) -output $(MENU_APP)/Contents/MacOS/trailmix-menu
	codesign --force --sign - $(MENU_APP)

test-menu:
	mkdir -p .build/swift-cache
	xcrun swiftc -swift-version 6 -parse-as-library -module-cache-path .build/swift-cache native/MenuModel.swift tests/MenuModelChecks.swift -o .build/trailmix-menu-checks
	.build/trailmix-menu-checks
	go test -race ./internal/recorder -run 'Test(Menu|Tmux|Observer|Brief)'

# Source-only keyboard picker, independent of the status menu.
.PHONY: launcher test-launcher
launcher: bin/trailmix
	mkdir -p .build/swift-cache
	set -e; for arch in $(ARCHS); do \
		goarch=$$arch; if [ $$arch = x86_64 ]; then goarch=amd64; fi; \
		GOOS=darwin GOARCH=$$goarch CGO_ENABLED=1 MACOSX_DEPLOYMENT_TARGET=15.0 go build -trimpath -buildmode=c-archive -o .build/trailmix-launcher-$$arch.a ./cmd/launcher; \
		xcrun swiftc -swift-version 6 -O -parse-as-library -target $$arch-apple-macosx15.0 -module-cache-path .build/swift-cache -import-objc-header .build/trailmix-launcher-$$arch.h native/PickerModel.swift native/Picker.swift .build/trailmix-launcher-$$arch.a -framework Security -o .build/trailmix-launcher-$$arch; \
	done
	lipo -create $(ARCHS:%=.build/trailmix-launcher-%) -output bin/trailmix-launcher
	codesign --force --sign - bin/trailmix-launcher

test-launcher:
	mkdir -p .build/swift-cache
	xcrun swiftc -swift-version 6 -parse-as-library -module-cache-path .build/swift-cache native/PickerModel.swift tests/PickerChecks.swift -o .build/trailmix-picker-checks
	.build/trailmix-picker-checks
	go test -race ./internal/recorder -run 'Test(Launcher|Panel|SkillContract)'

# Installs a self-contained copy, so the checkout can move or be rebuilt.
# Paths are quoted so a prefix with spaces cannot split into other targets.
install: build
	rm -rf '$(LIBDIR)'
	mkdir -p '$(LIBDIR)' '$(PREFIX)/bin'
	cp bin/trailmix '$(LIBDIR)/trailmix'
	ditto $(CAPTURE_APP) '$(LIBDIR)/TrailMixCapture.app'
	ln -sf '$(LIBDIR)/trailmix' '$(PREFIX)/bin/trailmix'

uninstall:
	rm -f '$(PREFIX)/bin/trailmix'
	rm -rf '$(LIBDIR)'

dist: clean
	$(MAKE) build ARCHS="arm64 x86_64" VERSION=$(VERSION)
	mkdir -p $(DIST)
	cp bin/trailmix LICENSE README.md $(DIST)/
	mkdir -p $(DIST)/docs/features
	cp docs/README.md docs/assistant.md docs/changelog.md docs/development.md \
		docs/getting-started.md docs/macos.md docs/meetings.md docs/neovim.md \
		docs/recording.md docs/scripting.md docs/storage.md docs/transcription.md \
		docs/workspaces.md $(DIST)/docs/
	cp docs/features/citation-benchmark.md docs/features/transcription-fixture-replay.md $(DIST)/docs/features/
	ditto $(CAPTURE_APP) $(DIST)/TrailMixCapture.app
	COPYFILE_DISABLE=1 tar -C dist -czf $(DIST).tar.gz $(notdir $(DIST))
	cd dist && shasum -a 256 $(notdir $(DIST)).tar.gz > $(notdir $(DIST)).tar.gz.sha256

clean:
	rm -rf bin dist .build/trailmix-*

test: build test-menu test-launcher
	go test -race ./...
	$(CAPTURE) self-test
	$(MAKE) test-neovim

test-neovim:
	nvim --headless -u NONE --noplugin -i NONE -l tests/nvim/timestamp.lua
	nvim --headless -u NONE --noplugin -i NONE -l tests/nvim/transcript.lua
	nvim --headless -u NONE --noplugin -i NONE -l tests/nvim/capture_health.lua
	nvim --headless -u NONE --noplugin -i NONE -l tests/nvim/note_jump.lua
	nvim --headless -u NONE --noplugin -i NONE -l tests/nvim/note_open.lua
	nvim --headless -u NONE --noplugin -i NONE -l tests/nvim/ask.lua
	nvim --headless -u NONE --noplugin -i NONE -l tests/nvim/ask_context.lua
	nvim --headless -u NONE --noplugin -i NONE -l tests/nvim/panel_positions.lua
	nvim --headless -u NONE --noplugin -i NONE -l tests/nvim/answer_follow.lua
	nvim --headless -u NONE --noplugin -i NONE -l tests/nvim/recap.lua
	nvim --headless -u NONE --noplugin -i NONE -l tests/nvim/auto_title.lua
