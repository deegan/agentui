GO ?= go
BUILD = CGO_ENABLED=0 $(GO) build -mod=readonly -buildvcs=false -trimpath -ldflags="-s -w"
TARGETS = linux-amd64 darwin-amd64 darwin-arm64 windows-amd64 windows-arm64

.PHONY: build dist test check check-macos check-windows

build:
	$(BUILD) .

dist:
	@set -e; for target in $(TARGETS); do \
		echo "Building $$target"; \
		GOOS=$${target%-*} GOARCH=$${target#*-} $(BUILD) -o "dist/$$target/" .; \
	done
	$(GO) run -mod=readonly -buildvcs=false ./internal/pack $(TARGETS)

test:
	CGO_ENABLED=0 $(GO) test -mod=readonly -buildvcs=false -trimpath -count=1 ./...

check-macos:
	GOOS=darwin GOARCH=arm64 $(BUILD) -o /dev/null .
	GOOS=darwin GOARCH=amd64 $(BUILD) -o /dev/null .

check-windows:
	GOOS=windows GOARCH=amd64 $(BUILD) -o /dev/null .
	GOOS=windows GOARCH=arm64 $(BUILD) -o /dev/null .

check: test check-macos check-windows
	$(GO) vet -mod=readonly -buildvcs=false ./...
	CGO_ENABLED=1 $(GO) test -mod=readonly -buildvcs=false -race -count=1 ./...
