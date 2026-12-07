# Transaction check

Method: real MySQL BEFORE INSERT trigger raises SQLSTATE 45000 on jobs.
Scope: first submission and overwrite of an existing answer.
Criterion: failing to enqueue rolls back both the new/updated submission and
the job; prior content and teacher grades remain intact.

Command: `make check-integration`.
Cases: `TestSubmitRollbackWhenQueueFails`, `TestFailedOverwriteKeepsPreviousAnswer`.
The trigger exists only in a randomly named temporary database, dropped on exit.

Before: both cases failed (orphan row, overwritten answer). After: a shared
transaction provides rollback. Raw before output is in
`reports/evidence/regression-before.txt`; final run is referenced in `report.md`.

Migration 008 is expand-only. Repeated startup tolerates only duplicate-column
1060 for this migration. No old columns/data are removed. Rollback deployment
must retain the additive revision column, and workers must not mix old and new
versions while new revision tasks are outstanding.
