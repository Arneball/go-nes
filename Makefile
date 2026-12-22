# Go-NES: build, test and run the emulator.
# Each target documents itself with a "## description" comment on its line;
# `make` (or `make help`) lists them.

ROM ?= roms
APP := macos/build/DerivedData/Build/Products/Debug/Go-NES.app

.DEFAULT_GOAL := help
.PHONY: help run build test test-short vet fmt check bench libnes xcodeproj app run-app release release-adhoc clean

help: ## List the targets
	@grep -E '^[a-zA-Z_-]+:.*## ' $(MAKEFILE_LIST) | \
		awk 'BEGIN {FS = ":.*## "}; {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'

run: ## Play in the GLFW front end: ROM=game.nes or a folder (default: roms)
	go run . "$(ROM)"

build: ## Build the GLFW front end as ./nes-bin
	go build -o nes-bin .

test: ## Run all tests, test ROMs included
	go test ./...

test-short: ## Run the quick tests, skipping the slow test ROMs
	go test -short ./...

vet: ## Run go vet
	go vet ./...

fmt: ## Format the Go code with gofmt
	gofmt -w nes ui util cmd main.go macos/libnes

check: vet test ## Vet, check formatting and run all tests
	@test -z "$$(gofmt -l nes ui util cmd main.go macos/libnes)" || \
		{ echo "gofmt needed:"; gofmt -l nes ui util cmd main.go macos/libnes; exit 1; }

bench: ## Run the benchmarks
	go test -run XXX -bench . ./...

libnes: ## Build the Go core as a C archive for the macOS app
	macos/build-libnes.sh

xcodeproj: ## Regenerate Go-NES.xcodeproj from project.yml (needs xcodegen)
	cd macos && xcodegen generate

app: libnes ## Build the macOS app (Debug)
	cd macos && xcodebuild -project Go-NES.xcodeproj -scheme Go-NES \
		-configuration Debug -destination 'platform=macOS,arch=arm64' \
		-derivedDataPath build/DerivedData build -quiet

run-app: app ## Build and open the macOS app
	open "$(APP)"

release: ## Build a signed, notarized Go-NES.dmg (needs a Developer ID)
	macos/release.sh

release-adhoc: ## Build a self-signed Go-NES.dmg (no Apple account needed)
	macos/release.sh --adhoc

clean: ## Remove build output (nes-bin and macos/build)
	rm -rf nes-bin macos/build
