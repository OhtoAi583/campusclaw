# Monitoring acceptance

2026-12-07: real Prometheus -> Alertmanager -> local HTTP notification receiver
exercise passed. [Machine evidence](evidence/monitoring.json).
After the final restart and browser run, [all three skills](evidence/skills-final.json)
also report successful real calls; [scrape health](evidence/monitoring-health.json)
confirms the application is reachable.

The dashboard provisions skill calls, error ratio, HTTP P95 and queue depth.
All three required skills have bounded named counters; routes do not contain raw
user identifiers. `/metrics` is internal and returns 404 through the public web.

Start `python3 scripts/local-demo.py up --monitoring`. Prometheus is on
http://127.0.0.1:9090 and Grafana on http://127.0.0.1:3000. Grafana's randomly
generated password is in ignored `.local-demo/.env` (`GRAFANA_PASSWORD`), username
`admin`. All monitoring ports bind loopback.

Run `python3 scripts/monitoring-smoke.py`: temporarily disable mistake-explain in
the isolated demo, make actual failing calls every ten seconds, wait for error
ratio >1% continuously for five minutes, assert firing state and delivered JSON,
then restore the original skill state. No alert duration was shortened.
The receiver stores notification JSON under its own persistent volume.

This verifies a local notification destination. No email/chat recipient was
contacted; an authorized external channel remains a production configuration task.
