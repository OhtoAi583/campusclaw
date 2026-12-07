# Acceptance evidence map

| Area | Executable evidence | Remaining scope |
| --- | --- | --- |
| Login/roles/class isolation | TestHTTPAuthorizationAndIsolation; scripts/verify.sh | Public URL validation pending |
| Knowledge retrieval/source offsets | internal/kb and search tests; scripts/verify-retrieval.sh; scripts/eval-retrieval.sh | Re-run evaluation against deployment |
| Submission transaction | TestSubmitRollbackWhenQueueFails; TestFailedOverwriteKeepsPreviousAnswer | None in tested single-instance scope |
| Concurrent submissions | TestConcurrentIdenticalSubmissions | Multiple API replicas remain out of scope |
| Teacher precedence / late model | TestTeacherScoreSurvivesResubmission; TestLateGradingCannotOverwriteResubmission | Real model semantic evaluation is separate |
| Queue retry/recovery | TestLeaseRetryFailStateMachine; TestWorkerRetryExhaustionAndRecovery | Operational restart demonstrated separately |
| Streaming and tools | internal/llm/stream_test.go; internal/mcp/client_test.go | Real model behavior and UI demo |
| Deployment | scripts/check-deploy.py; scripts/container-smoke.py | Public deployment deferred by owner |
| Security | make check-security | No claim of a full penetration test |
| Performance | make check-performance | Short local baseline, not production capacity |
| Monitoring | deploy/monitoring; reports/monitoring.md | External notification channel deferred |
| Human acceptance | reports/feedback.md | Three participants and independent review pending |

This matrix tracks tested areas, not a claim that every historical OpenSpec
scenario has exhaustive automation. In particular tutor pedagogy and explanation
quality require real model output review and user feedback.
