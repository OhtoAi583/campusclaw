# Review 04: refresh-token rotation and model-call authorization

Date: 2026-12-07. Method: Codex code review plus real MySQL/HTTP tests.

Finding 1: `TokenService.Refresh` read and deleted a refresh token outside a
transaction. Concurrent requests could issue more than one successor; a failed
insert consumed the original. Fix: lock the token row and perform delete/insert
in one transaction. `TestSessionAndRefreshLifecycle` permits exactly one of 20
refreshes; `TestRefreshRollbackOnInsertFailure` proves the old token survives a
failed replacement. Cookie revocation and JWT expiry/tampering are also tested.

Finding 2: `/api/llm-calls` and `/api/llm-calls/{id}` required login but did not
scope SQL by class or owner. Full prompts could reveal another class's materials.
Fix: class from the server session is mandatory; students see only their own
calls, teachers see their class. The HTTP acceptance test asserts empty lists,
identical missing/forbidden 404 responses, and successful teacher access.

Finding 3: streaming tool fallback called the public `Ask` method and could count
one solve-guide request twice. The internal nonstreaming implementation is now
shared without duplicating the metric wrapper.

Finding 4: actual browser acceptance reproduced a blank screen after a successful
streaming answer. The evidence endpoint cast raw SSE (`data: ...`) to JSON,
producing an empty HTTP 200 body; the UI dereferenced a null call record. Valid
JSON remains structured, while SSE/plain-text evidence is returned as a JSON
string. The HTTP test now round-trips raw SSE and NULL tools without corrupting
the outer response. The UI tolerates missing evidence and reports fetch failures.

Criteria: `make check` and `make check-security` pass. Local checks completed at
Go 1.27.4 with real isolated MySQL databases. Review is AI-assisted author review,
not an independent human approval. Main requires a separate approval.
