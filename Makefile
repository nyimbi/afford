.PHONY: build test vet canary canary-smoke mcp-smoke ci release install fmt clean

build:
	go build -o bin/afford ./cmd/afford

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -w ./cmd ./internal

canary: build
	./scripts/canary.sh

canary-smoke: build
	./scripts/canary_smoke.sh

mcp-smoke: build
	./scripts/mcp_smoke.sh

ci:
	llocal-ci --tier default

release:
	./scripts/release.sh $(VERSION)

install:
	go install ./cmd/afford

clean:
	rm -f bin/afford
