# Delivery requirements

## Atomic submission
- If inserting a grading job fails, neither a new submission nor an overwrite
  of an existing submission may remain committed.
- Twenty concurrent identical submissions produce one revision and one job.
- A changed answer creates a new revision; an older result cannot overwrite it.
- Teacher scores survive automatic grading and resubmission.

## Reproducibility
- Compose passes all required configuration, includes the MCP executable and CA
  certificates, and waits for API readiness before starting the public web entry.
- A clean checkout can run tests and build without private local files.
- Public deployment must be verified at its actual URL before marked complete.

## Evidence
- Quality and security checks fail closed and execute in CI before image build.
- At least three actual reviews and concurrency/transaction/authorization checks
  include method, criterion, commands and measured results.
- A controlled failing test is rejected and its repaired version passes.
- Feedback requires three actual people; recording/upload and independent review
  must remain pending until performed.
