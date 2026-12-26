STATICCHECK := honnef.co/go/tools/cmd/staticcheck

.PHONY: build check fmt vet lint test acceptance

build:
	CGO_ENABLED=0 go build -trimpath -o webb ./cmd/webb

check: fmt vet lint test

fmt:
	@test -z "$$(gofmt -l acceptance cmd internal)" || { gofmt -l acceptance cmd internal; echo "run gofmt -w on these files"; exit 1; }

vet:
	go vet ./...

lint:
	go tool $(STATICCHECK) ./...

test:
	go test -race ./...

# Runs the published Firecrawl SDKs against the server: needs Node, Python 3 and the network.
acceptance:
	go test -tags acceptance -count=1 ./acceptance
