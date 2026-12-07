#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
: "${TEST_MYSQL_DSN:?Set TEST_MYSQL_DSN}"
export PATH="$(go env GOPATH)/bin:$PATH"
command -v govulncheck >/dev/null
command -v gitleaks >/dev/null
# Scan the current tracked and new nonignored files, including uncommitted fixes.
scan_dir="$(mktemp -d)"
trap 'rm -rf "$scan_dir"' EXIT
git ls-files --cached --others --exclude-standard -z | while IFS= read -r -d '' file; do
  if [ -f "$file" ]; then printf '%s\0' "$file"; fi
done | tar --null -T - -cf - | tar -xf - -C "$scan_dir"
gitleaks dir "$scan_dir" --redact=100 --no-banner
(cd backend && govulncheck ./...)
(cd frontend && npm audit --audit-level=high)
(cd backend && go test -count=1 -v ./internal/server ./internal/assignments -run 'TestHTTPAuthorizationAndIsolation|TestSubmissionAuthorization')
