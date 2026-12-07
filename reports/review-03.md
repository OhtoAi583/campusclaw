# Review 03: reproducible deployment and dependency security

Date: 2026-12-07. Method: Codex AI review, Compose rendering, Gitleaks,
govulncheck, npm audit and container acceptance.

Findings: Compose omitted required JWT_SECRET and model configuration; the API
image omitted the MCP executable and trusted CA bundle. Web startup did not wait
for an operational API. The original frontend dependency graph reported 3 high
and 2 moderate vulnerable packages. The installed Go 1.27.1 standard library had
11 reachable vulnerabilities according to govulncheck.

Fix: explicit runtime environment, bundled MCP/reindex executables, CA bundle,
database readiness endpoint and dependency health condition; update Vite/router
and use Go 1.27.4 in module, Dockerfile and CI. Production proxy adds Secure to
the session cookie and hides /metrics from the public entry point.

Criterion and commands:
- `python3 scripts/check-deploy.py`: required configuration and private API/DB.
- `make check-security`: no Gitleaks leaks, no reachable Go vulnerability, no
  high/critical npm vulnerability, HTTP authorization counterexamples pass.
- `python3 scripts/container-smoke.py`: clean copy, readiness, login, MCP, image
  hygiene, and persistence across down/up without deleting volumes.

The Go scanner also reports vulnerabilities in unused dependency paths; the gate
uses its symbol reachability analysis and does not claim a clean module-wide SBOM.
Execution results and any remaining external limitations are in `report.md`.
