# Performance comparison

Measured 2026-12-07 on the same local macOS host, Go 1.27.4, Homebrew MySQL 26.7.0,
real HTTP, 300 assignments, concurrency 1/5/20, two seconds per combination.
Both runs use the same metric middleware and DB pool (16 open / 16 idle).
Only `ListAssignments` differs: baseline is its body at `1705298`; optimized
is the single-query implementation at `bab9325`. The original body was temporarily
restored for measurement and then the optimized body restored before committing.

| Endpoint | Concurrency | Before RPS | After RPS | Before P95 ms | After P95 ms | Errors |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| query | 1 | 66.97 | 1044.82 | 15.95 | 1.41 | 0 / 0 |
| query | 5 | 151.65 | 2017.56 | 39.61 | 3.38 | 0 / 0 |
| query | 20 | 199.30 | 2213.05 | 146.46 | 17.50 | 0 / 0 |
| submit | 1 | 1117.85 | 1155.96 | 1.18 | 1.04 | 0 / 0 |
| submit | 5 | 2516.28 | 3148.62 | 2.64 | 2.12 | 0 / 0 |
| submit | 20 | 2740.78 | 2957.06 | 8.17 | 8.15 | 0 / 0 |
| search | 1 | 2807.69 | 2255.97 | 0.45 | 0.83 | 0 / 0 |
| search | 5 | 6283.12 | 5240.89 | 1.17 | 1.48 | 0 / 0 |
| search | 20 | 5911.47 | 6437.52 | 11.78 | 11.62 | 0 / 0 |

Query optimization eliminates one query per assignment. At concurrency 20,
P95 falls about 88%; throughput grows about 11.1 times. Submit/search have no
claimed optimization and show normal short-run variation. Search corpus is the
small seeded teaching corpus; submission reuses the same answer to exercise
idempotency and excludes background model execution. These are local regression
thresholds, not production capacity estimates or model throughput claims.

Gate: each combination P95 <=1500 ms, >=10 RPS, zero errors.
Run `TEST_MYSQL_DSN=... make check-performance`.
Raw summaries: [before](evidence/bench-before.txt), [after](evidence/bench-after.txt).
An earlier run with the default two idle connections hit 32 search errors from
connection churn. That failed experiment is retained locally in ignored raw logs;
both reported runs use the corrected test pool. CI uses a separate MySQL 8 service.
