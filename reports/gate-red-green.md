# Actual gate exercise

Date: 2026-12-07. These are remote GitHub Actions results, not local-only claims.

| Phase | Commit | Run | Result |
| --- | --- | --- | --- |
| Controlled red | bab93258989a9ed895a0ded9bd0499f53e59eac8 | [47754708872](https://github.com/OhtoAi583/campusclaw/actions/runs/47754708872) | Failed at make check: TestDeliveryGateProbe |
| Intermediate | 6075cfcba783144ac480be2ac21c15f3771dd303 | 47755537887 | Cancelled by newer push, not counted as green |
| Fixed green | 9b9cf0f340d0360e5d2ff6d5461f826058c8f2b2 | [47755583059](https://github.com/OhtoAi583/campusclaw/actions/runs/47755583059) | All steps passed |

The red commit intentionally contains an explicitly labelled failing test;
`6075cfc` removes it. `9b9cf0f` adds model-call authorization and evidence tools.
The original genuine business regressions are separate evidence in
[regression-before.txt](evidence/regression-before.txt), rather than represented
by the artificial gate probe.

Green ran MySQL 8 integration tests, race/vet/coverage, frontend build, Gitleaks,
govulncheck, npm audit, authorization cases, all nine load scenarios, and Docker
build/save for API and web tagged with the commit SHA. The downloadable image
archive is a CI artifact, not a publicly deployed service or registry push.

Evidence: [red log](evidence/ci-red.txt), [green job/steps](evidence/ci-green.json),
[artifact inventory](evidence/ci-artifacts.json), [main protection](evidence/branch-protection.json).
Main requires strict `quality`, one independent approving review and resolved
conversations, applies to administrators, and disallows force pushes/deletion.
No merge or independent human review is claimed. Subsequent documentation commits
also run this same workflow; final head status is visible on the draft PR.
