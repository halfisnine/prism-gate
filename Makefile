.PHONY: deps frontend format contracts check check-backlog build smoke test-ui

deps:
	npm --prefix web ci
	.dev/run go mod download

frontend:
	npm --prefix web run build

format:
	.dev/run go fmt ./...

contracts:
	.dev/run go run ./cmd/contracts

check: frontend
	.dev/run go run ./cmd/contracts -check
	.dev/run go vet ./...
	CGO_ENABLED=1 .dev/run go test -race -count=1 ./...

check-backlog:
	python3 scripts/check-backlog.py

build: frontend
	.dev/run go build -trimpath -buildvcs=false -o /artifacts/prismgate ./cmd/prismgate

smoke: build
	python3 scripts/smoke.py

test-ui: build
	npm --prefix web run test:ui
