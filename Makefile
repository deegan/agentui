GO ?= go

.PHONY: build test check

build:
	CGO_ENABLED=0 $(GO) build -mod=readonly -buildvcs=false -trimpath -ldflags="-s -w" -o agentui .

test:
	CGO_ENABLED=0 $(GO) test -mod=readonly -buildvcs=false -trimpath -count=1 ./...

check: test
	$(GO) vet -mod=readonly -buildvcs=false ./...
	CGO_ENABLED=1 $(GO) test -mod=readonly -buildvcs=false -race -count=1 ./...
