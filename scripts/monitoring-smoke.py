"""Exercise a real local alert using reversible skill failure injection."""
import http.cookiejar
import json
from pathlib import Path
import subprocess
import time
import urllib.parse
import urllib.request
from urllib.error import HTTPError

root = Path(__file__).resolve().parent.parent
base = "http://127.0.0.1:18088"
client = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))

def request(path, body=None):
    req = urllib.request.Request(base + path, json.dumps(body).encode() if body is not None else None,
                                 {"Content-Type": "application/json"})
    try:
        with client.open(req, timeout=35) as response:
            return response.status, json.load(response)
    except HTTPError as error:
        return error.code, json.load(error)

def prom(query):
    url = "http://127.0.0.1:9090/api/v1/query?" + urllib.parse.urlencode({"query": query})
    with urllib.request.urlopen(url, timeout=10) as response:
        return json.load(response)

assert request("/api/login", {"username": "teacher_a", "password": "CampusDemo2026!"})[0] == 200
skills = request("/api/skills")[1]["items"]
original = next(x for x in skills if x["id"] == "mistake-explain")["enabled"]
evidence = {"injection": "disable mistake-explain, invoke protected explain endpoint every 10 seconds",
            "scope": "campusclaw-local-demo only; real application errors, no model execution",
            "started_at": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())}
try:
    assert request("/api/skills/mistake-explain/disable", {})[0] == 200
    for attempt in range(45):
        code, _ = request("/api/submissions/999999/explain", {})
        assert code >= 400, code
        data = prom('ALERTS{alertname="SkillErrorRate",alertstate="firing"}')
        if data["data"]["result"]:
            evidence["firing"] = data
            time.sleep(12)
            break
        if attempt % 3 == 0:
            print(f"Alert pending: {attempt * 10}s; injection HTTP {code}", flush=True)
        time.sleep(10)
    else:
        raise RuntimeError("SkillErrorRate did not fire within 450 seconds")
finally:
    action = "enable" if original else "disable"
    assert request("/api/skills/mistake-explain/" + action, {})[0] == 200
    evidence["original_skill_state_restored"] = True
raw = subprocess.check_output(["docker", "exec", "campusclaw-local-demo-alert-receiver-1", "cat", "/data/alerts.jsonl"], text=True)
received = [json.loads(line) for line in raw.splitlines()]
evidence["received"] = [x for x in received if any(a["labels"]["alertname"] == "SkillErrorRate" for a in x["alerts"])]
assert evidence["received"], "Prometheus fired but webhook did not receive the notification"
evidence["metrics"] = prom("skill_invocations_total")
(root / "reports/evidence/monitoring.json").write_text(json.dumps(evidence, indent=2) + "\n")
print("PASS real SkillErrorRate fired after 5 minutes and reached the local notification receiver; skill restored")
