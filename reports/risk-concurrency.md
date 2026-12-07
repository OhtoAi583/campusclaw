# Concurrency check

Method: real MySQL, 20 concurrent Go callers, controlled HTTP model response.
Scope: duplicate submits, answer revisions, teacher grade priority, stale jobs.
Criterion: one task for identical concurrent content; no old result or old
failure can change a newer revision; teacher score survives resubmission.

Command: `make check-integration`.
Cases: `TestConcurrentIdenticalSubmissions`,
`TestLateGradingCannotOverwriteResubmission`,
`TestTeacherScoreSurvivesResubmission`.

Original failure: twenty requests created twenty jobs. Evidence:
`reports/evidence/regression-before.txt`. Fix and final run are referenced in
`reports/review-01.md`, `reports/review-02.md` and `report.md`.

Boundary: repeated identical content reuses the current job, except a failed job
can be retried. Intentionally grading the same successful answer again requires
a future explicit regrade action. This deployment remains single instance.
