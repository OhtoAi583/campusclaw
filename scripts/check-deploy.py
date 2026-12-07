"""Validate rendered Compose without displaying configuration values."""
import json
import os
import subprocess

env = dict(os.environ)
for key in ("DB_ROOT_PASSWORD", "DB_NAME", "DB_USER", "DB_PASSWORD", "SESSION_SECRET",
            "JWT_SECRET", "SEED_TEACHER_A_PASSWORD", "SEED_STUDENT_A1_PASSWORD",
            "SEED_STUDENT_B1_PASSWORD"):
    env[key] = "validation-only"
rendered = subprocess.check_output(
    ["docker", "compose", "--env-file", "/dev/null", "config", "--format", "json"], env=env)
services = json.loads(rendered)["services"]
api = services["api"]
for key in ("JWT_SECRET", "CHAT_API_KEY", "CHAT_API_BASE", "CHAT_MODEL"):
    assert key in api["environment"], f"API missing {key}"
assert not api.get("ports") and not services["db"].get("ports")
assert api["healthcheck"] and services["web"]["depends_on"]["api"]["condition"] == "service_healthy"
with open("backend/Dockerfile") as source:
    dockerfile = source.read()
assert "/app/bin/mcp-demo" in dockerfile and "ca-certificates" in dockerfile
print("deployment configuration: PASS")
