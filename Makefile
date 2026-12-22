GO ?= go
BUILD = CGO_ENABLED=0 $(GO) build -mod=readonly -buildvcs=false -trimpath -ldflags="-s -w"

.PHONY: build test check check-macos check-windows

build:
	$(BUILD) .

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
