# Review 01: submission transactions and concurrent retries

Date: 2026-12-07. Method: Codex AI code review followed by real MySQL fault injection.
Reviewed `backend/internal/assignments/assignments.go` and `internal/jobs/jobs.go`.

Criterion: submission and grading task are atomic; twenty simultaneous identical
requests create one job; a failed overwrite preserves the previous answer.

Before: the submission used a separate autocommit, and UnixNano made every
deduplication key unique. Three tests failed on commit `1705298`:
one orphan submission, twenty jobs, and overwritten content after queue failure.
Raw output: `reports/evidence/regression-before.txt`.

Fix: a single transaction locks the unique submission row, reuses the current
same-content job and increments revision only for a changed answer or failed job.
The task is inserted through that transaction. No LLM call holds a database lock.

Reproduce: `make check-integration`. Tests:
`TestSubmitRollbackWhenQueueFails`, `TestConcurrentIdenticalSubmissions`,
`TestFailedOverwriteKeepsPreviousAnswer`. Final output is linked from `report.md`.
This is a review performed during this delivery, not a retrospective claim that
the November commits had passed this review.
