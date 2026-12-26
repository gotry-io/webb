STATICCHECK := honnef.co/go/tools/cmd/staticcheck

.PHONY: build check fmt vet lint test

# A release sets VERSION. Without it, webb names the commit it was built from.
build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o webb ./cmd/webb

# The website is a module of its own (docs/design/website.md), checked like the rest. Its
# tests make it of the documents, so a link that leads nowhere fails them. Go does not see
# that a file outside a module changed and would give their last result: -count=1 runs them.
check: fmt vet lint test

fmt:
	@test -z "$$(gofmt -l cmd internal packaging website)" || { gofmt -l cmd internal packaging website; echo "run gofmt -w on these files"; exit 1; }

vet:
	go vet ./...
	go -C website vet ./...

lint:
	go tool $(STATICCHECK) ./...
	cd website && "$$(go -C .. tool -n $(STATICCHECK))" ./...

test:
	go test -race ./...
	go -C website test -race -count=1 ./...
