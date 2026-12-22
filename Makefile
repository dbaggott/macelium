BINARY  := macelium
VERSION := $(shell cat VERSION)
PKG     := github.com/dbaggott/macelium/internal/cli
LDFLAGS := -s -w -X $(PKG).Version=$(VERSION)

.PHONY: build notifier harness test gotest shelltest lint fmt clean help

help:
	@echo "Targets: build notifier harness test gotest shelltest lint fmt clean"

build:
	go build -ldflags '$(LDFLAGS)' -o $(BINARY) .

# The app that posts the notifications, universal and ad-hoc signed.
# NOTIFIER_ID is for trying it out: macOS asks about notifications once per
# bundle identifier.
#
# macOS lets an app remove only the notifications posted under its own code
# identity (observed on macOS 27.2). An ad-hoc signature's default identity is
# the build's hash, so the signature names the identifier, which every release
# shares.
NOTIFIER    := notifier/.build/Macelium.app
NOTIFIER_ID := dev.dnbg.macelium

notifier:
	rm -rf notifier/.build
	mkdir -p $(NOTIFIER)/Contents/MacOS $(NOTIFIER)/Contents/Resources
	swiftc -O -target arm64-apple-macos13.0 -o notifier/.build/arm64 notifier/main.swift
	swiftc -O -target x86_64-apple-macos13.0 -o notifier/.build/x86_64 notifier/main.swift
	lipo -create -output $(NOTIFIER)/Contents/MacOS/Macelium notifier/.build/arm64 notifier/.build/x86_64
	cp notifier/icon.icns $(NOTIFIER)/Contents/Resources/
	cp notifier/Info.plist $(NOTIFIER)/Contents/
	plutil -replace CFBundleIdentifier -string $(NOTIFIER_ID) $(NOTIFIER)/Contents/Info.plist
	plutil -replace CFBundleShortVersionString -string $(VERSION) $(NOTIFIER)/Contents/Info.plist
	plutil -replace CFBundleVersion -string $(VERSION) $(NOTIFIER)/Contents/Info.plist
	codesign --force --sign - -r='designated => identifier "$(NOTIFIER_ID)"' $(NOTIFIER)

# The test build: the hidden commands and stand-ins the shell tests drive.
harness:
	go build -tags harness -ldflags '$(LDFLAGS)' -o tests/.build/$(BINARY)-harness .

test: gotest shelltest

gotest:
	go test -race -cover -tags harness ./...

shelltest: build harness
	tests/run.sh

lint:
	for goos in darwin linux; do \
		GOOS=$$goos golangci-lint run ./... || exit 1; \
		GOOS=$$goos golangci-lint run --build-tags harness ./... || exit 1; \
	done
	@test -z "$$(gofmt -l .)" || { echo "gofmt needed:"; gofmt -l .; exit 1; }

fmt:
	gofmt -w .

clean:
	rm -f $(BINARY)
	rm -rf dist tests/.build notifier/.build
