SHELL := /bin/bash
.PHONY: check check-security check-integration check-performance tools build

check:
	bash scripts/check.sh

check-security:
	bash scripts/check-security.sh

check-integration:
	@test -n "$$TEST_MYSQL_DSN" || (echo 'Set TEST_MYSQL_DSN to a disposable MySQL server'; exit 2)
	cd backend && go test -count=1 -race -v ./internal/assignments ./internal/jobs ./internal/server

check-performance:
	@test -n "$$TEST_MYSQL_DSN" || (echo 'Set TEST_MYSQL_DSN'; exit 2)
	cd backend && RUN_BENCH=1 BENCH_GATE=1 go test -count=1 -timeout=3m -v ./internal/server -run '^TestHTTPPerformance$$'

tools:
	go install golang.org/x/vuln/cmd/govulncheck@v1.10.0
	go install github.com/zricethezav/gitleaks/v8@v8.30.1

build:
	cd backend && go build -o ../bin/server ./cmd/server && go build -o ../bin/mcp-demo ./cmd/mcp-demo
	cd frontend && npm ci && npm run build
