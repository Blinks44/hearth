LINT := go tool -modfile=tools/go.mod golangci-lint
VERSION := $(shell sed -n 's/.*"version":[[:space:]]*"\([^"]*\)".*/\1/p' mygo.json | head -n1)
HOST_OS := $(shell go env GOOS)
HOST_ARCH := $(shell go env GOARCH)
DMG_SETTINGS := packaging/macos/dmg_settings.py
DMG_BG := packaging/macos/dmg-background.png
DMGBUILD_VENV := .local/dmgbuild-venv
DMGBUILD := $(DMGBUILD_VENV)/bin/dmgbuild

.PHONY: dev build build-release build-macos build-windows build-linux test e2e lint fmt check

$(DMGBUILD):
	python3 -m venv $(DMGBUILD_VENV)
	$(DMGBUILD_VENV)/bin/pip install --quiet dmgbuild

dev: ## run the app with live reload
	go tool mygo dev

build: ## package the app for this machine into build/
ifeq ($(HOST_OS),darwin)
	$(MAKE) $(DMGBUILD)
	GOFLAGS=-tags=mygo_nowebview go tool mygo build -skip-dmg
	$(DMGBUILD) --detach-retries 5 -s $(DMG_SETTINGS) -D app=build/darwin-$(HOST_ARCH)/Hearth.app -D bg=$(DMG_BG) Hearth build/darwin-$(HOST_ARCH)/hearth-$(VERSION)-$(HOST_ARCH).dmg
else
	GOFLAGS=-tags=mygo_nowebview go tool mygo build
endif

build-release: ## package every release target into build/: macOS, Windows and Linux on amd64 and arm64
ifeq ($(HOST_OS),darwin)
	$(MAKE) $(DMGBUILD)
	GOFLAGS=-tags=mygo_nowebview go tool mygo build -platform darwin/arm64,darwin/amd64,windows/amd64,windows/arm64,linux/amd64,linux/arm64 -skip-dmg
	$(DMGBUILD) --detach-retries 5 -s $(DMG_SETTINGS) -D app=build/darwin-arm64/Hearth.app -D bg=$(DMG_BG) Hearth build/darwin-arm64/hearth-$(VERSION)-arm64.dmg
	$(DMGBUILD) --detach-retries 5 -s $(DMG_SETTINGS) -D app=build/darwin-amd64/Hearth.app -D bg=$(DMG_BG) Hearth build/darwin-amd64/hearth-$(VERSION)-amd64.dmg
else
	GOFLAGS=-tags=mygo_nowebview go tool mygo build -platform darwin/arm64,darwin/amd64,windows/amd64,windows/arm64,linux/amd64,linux/arm64
endif

# arm64 targets for local VM testing
build-macos: $(DMGBUILD) ## package for macOS arm64 into build/darwin-arm64
	GOFLAGS=-tags=mygo_nowebview go tool mygo build -platform darwin/arm64 -skip-dmg
	$(DMGBUILD) --detach-retries 5 -s $(DMG_SETTINGS) -D app=build/darwin-arm64/Hearth.app -D bg=$(DMG_BG) Hearth build/darwin-arm64/hearth-$(VERSION)-arm64.dmg

build-windows: ## package for Windows arm64 into build/windows-arm64
	GOFLAGS=-tags=mygo_nowebview go tool mygo build -platform windows/arm64

build-linux: ## package for Linux arm64 into build/linux-arm64
	GOFLAGS=-tags=mygo_nowebview go tool mygo build -platform linux/arm64

test:
	go test ./...

e2e: ## build the app with the automation plugin and walk its pages (needs a desktop session)
	go test -tags e2e -count=1 -v ./e2e

lint:
	$(LINT) run
	go tool mygo vet .

fmt:
	$(LINT) fmt

check: ## everything CI runs: formatting, lint, mygo vet, catalogs, race tests + UI tests
	$(LINT) fmt --diff
	$(LINT) run
	go tool mygo vet .
	go tool mygo i18n check
	go test -race -timeout 15m $$(go list ./... | grep -v '/internal/ui$$')
	go test -timeout 15m ./internal/ui
