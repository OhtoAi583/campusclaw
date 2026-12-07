# CampusClaw engineering rules

Harness: Codex. Read the relevant OpenSpec scenarios before changing behavior.
Keep the existing Go standard-library HTTP / MySQL / React architecture. Do not
expose cross-class resource existence, raw credentials or internal file paths.

## Seven review categories

| Category | Question | Check and criterion |
| --- | --- | --- |
| API entry | Are authentication, roles, parameters and status codes correct? | `make check-integration`: HTTP 400/401/403/404 assertions |
| Business logic | Do state changes match the spec, including teacher precedence? | AI review plus submission and queue scenarios; all assertions pass |
| Database | Are writes atomic, migrations repeatable and lookups indexed? | Rollback injection, repeated migration, query-plan inspection and load comparison |
| Shared helpers | Do boundary and error cases have coverage? | `make check`: race detector, vet and explicit coverage thresholds |
| Error handling | Do timeout, failed enqueue and retries leave consistent state? | Inject queue failures and model errors; stale jobs cannot overwrite revisions |
| Security | Can roles/classes be bypassed or secrets/dependencies leak? | `make check-security`: Gitleaks, govulncheck, npm audit and authorization cases |
| Performance | Do latency and throughput meet the declared baseline? | `make check-performance`: P95 <= 1500ms, >=10 req/s, zero errors per scenario |

## Delivery rules

- AI review must identify actual files, method, criterion and result. Never invent
  historical reviews, user feedback, benchmark numbers or deployment success.
- Unit tests alone do not establish a gate. CI and main branch protection must
  require the same local commands; all integration suites must run with MySQL.
- Use a new change and isolated test databases. Never truncate the working DB.
- Revision-gated writes must preserve teacher scores and newer student answers.
- Record human-only decisions and any resulting regression rule; do not mark an
  independent review completed when the same author performed it.
- No direct main pushes. Open a draft PR with evidence and wait for actual review.
