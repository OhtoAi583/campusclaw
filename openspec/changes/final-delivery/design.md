# Decisions

1. Add a monotonically increasing submission revision (expand-only migration).
   Serialize each student's submission using its unique database row. Repeating
   identical content reuses the current job unless it has failed. Changed content
   or retrying a failed job creates a new revision. Submission and job commit in
   the same transaction. Older workers may finish, but cannot update a newer row.
2. Keep the MySQL queue. A separate broker is unnecessary for the single-instance
   course deployment. Test it against a real isolated database, not SQL mocks.
3. Use the same Make targets locally and in GitHub Actions. Integration tests
   create unique temporary databases and never reset the existing application DB.
4. Monitoring is internal-only; metrics contain no prompts, credentials or user
   identifiers. Readiness checks database connectivity separately from liveness.
5. Preserve the earlier report as historical material. The root report identifies
   actual results and explicitly lists external acceptance still outstanding.
