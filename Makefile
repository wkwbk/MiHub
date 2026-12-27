.PHONY: dev dev-master dev-desktop dev-web build build-master build-worker build-desktop test vet check-fmt fuzz e2e clean

dev:
	@echo "Start backend and frontend in separate terminals:"
	@echo "  Terminal 1: make dev-master"
	@echo "  Terminal 2: make dev-web"

dev-master:
	ADMIN_PASSWORD=$${ADMIN_PASSWORD:-dev-password} go run ./cmd/master

dev-desktop:
	go run ./cmd/desktop

dev-web:
	pnpm --dir web dev

build:
	go run ./scripts/build.go -target all

build-master:
	go run ./scripts/build.go -target master

build-worker:
	go run ./scripts/build.go -target worker

build-desktop:
	go run ./scripts/build.go -target desktop

test:
	CGO_ENABLED=0 go test -count=1 ./...
	pnpm --dir web test

vet:
	CGO_ENABLED=0 go vet ./...

check-fmt:
	@unformatted=$$(gofmt -l cmd internal scripts); if [ -n "$$unformatted" ]; then echo "Unformatted Go files:"; echo "$$unformatted"; exit 1; fi

fuzz:
	CGO_ENABLED=0 go test -fuzz=FuzzParseURLToNodeIR -fuzztime=5s ./internal/core
	CGO_ENABLED=0 go test -fuzz=FuzzExtractNodeIRs -fuzztime=5s ./internal/core
	CGO_ENABLED=0 go test -fuzz=FuzzApplyFilterRulesAndOperators -fuzztime=5s ./internal/core

e2e: build-master
	pnpm --dir web exec playwright test

clean:
	rm -rf bin build release-dist .mygo cmd/desktop/.mygo cmd/desktop/dist web/test-results web/playwright-report
