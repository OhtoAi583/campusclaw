# Authorization check

Method: requests to an actual local HTTP server backed by an isolated MySQL DB.
Scope: unauthenticated access, student writes, cross-class material/submission/
job access, model-call class/owner scope, query scope, malicious login input and readiness failure.
Criterion: 401 unauthenticated, 403 wrong role, byte-identical 404 for missing
versus cross-class resources, 400 invalid parameters, no foreign class hits.

Command: `make check-security` or `make check-integration`.
Cases: `TestHTTPAuthorizationAndIsolation`, `TestSubmissionAuthorization`.

The initial test used a generic query containing words also found in B-class
material. A B-class result is not an isolation leak. The final test uses the
existing evaluation set's A-class-exclusive query; it requires empty B results
in all three modes, in addition to direct cross-class 404 checks.

The current deployment trusts reverse-proxy forwarding headers. API is not
published directly by Compose; production traffic must pass through that proxy.
