# Deployment acceptance

The isolated clean-copy container test uses a newly generated Compose project,
temporary credentials, an actual MySQL 8 container, and separate data volumes.
It asserts readiness, login, MCP word_count discovery, no .env in the API image,
CA certificates, and identical material data after down/up without volume deletion.
Only its own volumes are removed after the test.

Run `python3 scripts/container-smoke.py`. Optional image/proxy overrides are
supported for networks that cannot reach official registries; checksum checking
remains enabled. Production defaults use official image names.

The persistent local demo is a different project, `campusclaw-local-demo`.
Run `python3 scripts/local-demo.py up --build --monitoring`; open
http://127.0.0.1:18088. Accounts: teacher_a / student_a1 / student_b1.
Demo-only password: `CampusDemo2026!`. Runtime secrets are randomly generated in
ignored `.local-demo/.env`; the model configuration is copied privately from the
existing .env when the demo is first created. `down` preserves demo volumes.

Read [production instructions](../docs/deploy-prod.md) when a server is available.
No public deployment is claimed. User explicitly deferred it on 2026-12-07.
