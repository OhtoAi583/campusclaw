#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
: "${TEST_MYSQL_DSN:?Set TEST_MYSQL_DSN; integration checks must not silently skip}"
mkdir -p reports/evidence
unformatted="$(find backend -name '*.go' -not -path '*/vendor/*' -exec gofmt -l {} +)"
if [ -n "$unformatted" ]; then printf 'Run gofmt on:\n%s\n' "$unformatted"; exit 1; fi
(
  cd backend
  go vet ./...
  go test -count=1 -race -timeout=3m -coverprofile=../reports/evidence/coverage.out ./...
  go tool cover -func=../reports/evidence/coverage.out | tail -1
)
python3 scripts/check-coverage.py reports/evidence/coverage.out
(cd frontend && npm ci && npm run build)
python3 scripts/check-deploy.py
