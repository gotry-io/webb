STATICCHECK := honnef.co/go/tools/cmd/staticcheck

.PHONY: build check fmt vet lint test

# A release sets VERSION. Without it, webb names the commit it was built from.
build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o webb ./cmd/webb

check: fmt vet lint test

fmt:
	@test -z "$$(gofmt -l cmd internal packaging)" || { gofmt -l cmd internal packaging; echo "run gofmt -w on these files"; exit 1; }

vet:
	go vet ./...

lint:
	go tool $(STATICCHECK) ./...

test:
	go test -race ./...
