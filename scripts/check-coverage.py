import sys
from collections import defaultdict

totals = defaultdict(lambda: [0, 0])
with open(sys.argv[1]) as stream:
    next(stream)
    for line in stream:
        location, statements, hits = line.split()
        package = location.split("/internal/")[-1].split("/")[0]
        if "/internal/" not in location:
            continue
        totals[package][0] += int(statements)
        totals[package][1] += int(statements) if int(hits) else 0
# Explicit baseline gates; coverage is not a substitute for scenario assertions.
thresholds = {"auth": 35, "config": 65, "kb": 55, "llm": 65, "jobs": 50, "assignments": 25}
failed = False
for name, threshold in thresholds.items():
    total, covered = totals[name]
    actual = covered * 100 / total if total else 0
    print(f"coverage {name}: {actual:.1f}% >= {threshold}%")
    failed |= actual < threshold
sys.exit(1 if failed else 0)
