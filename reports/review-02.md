# Review 02: late results and teacher precedence

Date: 2026-12-07. Method: Codex AI review plus a blocked HTTP model test double.
Reviewed submission reads, grading updates and queue terminal failure handling.

Criterion: an answer submitted while an earlier model request is in flight must
not receive that earlier score or failure. Teacher grades must remain authoritative.

Finding: task payloads only identified assignment/student; result writes had no
answer revision condition. A model response could update a newer answer.

Fix: expand-only migration 008 adds revision (legacy rows/payloads retain zero).
Both successful and failed grading writes compare revisions. Terminal worker
callbacks close failed submission states after exhausted retries. Teacher score
columns are never reset by submission or automatic grading.

Reproduce: `make check-integration`. `TestLateGradingCannotOverwriteResubmission`
pauses an actual local HTTP model response, resubmits, resumes, and asserts the
new answer is still ungraded. `TestTeacherScoreSurvivesResubmission` asserts 91
remains the effective teacher score. The test double validates orchestration,
not the semantic quality of a real model's answer.

The same review was extended to explanation caching: a slow explanation could
write an old answer's text after resubmission. Cache writes now require the same
revision and a still-failing effective score. `TestLateExplanationCannotOverwriteResubmission`
blocks the model, changes the answer, and verifies no stale text is stored;
the caller receives a conflict instead of presenting obsolete guidance.
