.PHONY: check docs build test lint gosec

check: docs build test lint gosec

docs:
	git diff --check
	git diff --cached --check
	test -s README.md && test -s DESIGN.md
	grep -Fq '](DESIGN.md)' README.md

build:
	go build -o bin/kallisti-tui ./cmd/kallisti-tui

test:
	go test -race ./...

lint:
	test -z "$$(gofmt -l .)"
	go vet ./...
	golangci-lint run ./...

gosec:
	gosec ./...

.PHONY: integration
integration:
	sh testdata/builtin/run.sh

.PHONY: site site-test

site:
	npm --prefix site ci --ignore-scripts --no-audit --no-fund
	sh site/build.sh

site-test: site
	GOOS=js GOARCH=wasm go vet ./cmd/demo ./internal/inbox ./internal/session
	GOOS=js GOARCH=wasm go test -exec="$$(go env GOROOT)/lib/wasm/go_js_wasm_exec" ./internal/inbox -run "^TestDemo"
	node site/test.cjs
