# Builds and installs Alviss for the packages in this directory. Development
# builds use plain `go build` in the repository root (docs/ARCHITECTURE.md §7).

ROOT := $(abspath $(dir $(lastword $(MAKEFILE_LIST)))..)
BUILDDIR ?= $(ROOT)/build
PREFIX ?= /usr/local
DESTDIR ?=
GO ?= go

# The version is the output of git describe --tags (PLAT-015), falling back to
# git describe --tags --all where no tag is reachable.
VERSION := $(shell cd $(ROOT) && (git describe --tags 2>/dev/null || git describe --tags --all))

.PHONY: build install version clean

build:
	cd $(ROOT) && $(GO) build -trimpath -ldflags "-X main.version=$(VERSION)" -o $(BUILDDIR)/alviss .

install:
	install -Dm755 $(BUILDDIR)/alviss $(DESTDIR)$(PREFIX)/bin/alviss
	install -Dm644 $(ROOT)/packaging/alviss.desktop $(DESTDIR)$(PREFIX)/share/applications/alviss.desktop
	install -Dm644 $(ROOT)/media/alviss.png $(DESTDIR)$(PREFIX)/share/icons/hicolor/512x512/apps/alviss.png

version:
	@echo $(VERSION)

clean:
	rm -rf $(BUILDDIR)
