STATICCHECK := honnef.co/go/tools/cmd/staticcheck

.PHONY: build check fmt vet lint test client

# A release sets VERSION. Without it, webb names the commit it was built from.
build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o webb ./cmd/webb

# The website is a module of its own (docs/design/website.md), checked like the rest. Its
# tests make it of the documents, so a link that leads nowhere fails them. Go does not see
# that a file outside a module changed and would give their last result: -count=1 runs them.
check: fmt vet lint test client

fmt:
	@test -z "$$(gofmt -l clients cmd internal packaging website)" || { gofmt -l clients cmd internal packaging website; echo "run gofmt -w on these files"; exit 1; }

vet:
	go vet ./...
	go -C website vet ./...

lint:
	go tool $(STATICCHECK) ./...
	cd website && "$$(go -C .. tool -n $(STATICCHECK))" ./...

# The race detector makes a computation ten times slower, and finds nothing where one goroutine
# works. The packages that only compute are tested without it, and so are the tests in files
# with "//go:build !race": what a page or a document may take at most, and large pictures.
# These run one package after another, or they would measure each other.
COMPUTE = $(addprefix ./internal/,changedetection compare condition diff extract number pattern picture)
WITHOUT = $(filter-out $(COMPUTE:=/%),$(shell grep -rl '^//go:build !race' --include='*_test.go' ./cmd ./internal))
empty :=
space := $(empty) $(empty)

test:
	go test -race $$(go list ./... | grep -v -E '/internal/($(subst $(space),|,$(notdir $(COMPUTE))))$$')
	go test $(COMPUTE)
	go test -p 1 -run '^($(subst $(space),|,$(shell grep -ho '^func Test[A-Za-z0-9_]*' $(WITHOUT) | cut -c6-)))$$' $(sort $(dir $(WITHOUT)))
	go -C website test -race -count=1 ./...

# The library for TypeScript (docs/design/typescript.md). Without Node its own tests are left out,
# as those that need Chromium are without one. Whether it has all that the API has, Go's tests say.
client:
	@command -v npm > /dev/null || { echo "clients/typescript is not tested: there is no npm"; exit 0; }; \
	cd clients/typescript && npm ci --ignore-scripts --no-audit --no-fund --silent && npm test --silent
