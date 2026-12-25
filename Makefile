GO ?= go
MYGO := $(GO) tool mygo
PLATFORM ?=
OUT ?= dist
VERSION ?=
VERSION_FLAG := $(if $(strip $(VERSION)),-version "$(VERSION)")

.PHONY: help check package release screenshots

help:
	@echo "Dukou development tasks"
	@echo "  make check                              Run Go tests and static checks"
	@echo "  make package PLATFORM=windows/amd64     Build the Windows x64 installer"
	@echo "  make package PLATFORM=darwin/arm64      Build the macOS ARM64 disk image (on macOS)"
	@echo "  make release PLATFORM=...               Run checks, then package"
	@echo "  make screenshots                        Re-render native UI screenshots"
	@echo "Optional: OUT=dist VERSION=1.2.0"

check:
	$(GO) test ./... -count=1
	$(GO) vet ./...
	$(MYGO) vet .

ifneq ($(strip $(PLATFORM)),)
package:
	$(MYGO) build $(VERSION_FLAG) -platform "$(PLATFORM)" -o "$(OUT)"
else
package:
	@echo "PLATFORM is required. Example: make package PLATFORM=windows/amd64"
	@exit 2
endif

release: check package

screenshots: export DUKOU_SNAPSHOTS = 1
screenshots:
	$(GO) test . -run TestVisualSnapshots -count=1
	$(GO) test . -run TestTrayMenuSnapshot -count=1
