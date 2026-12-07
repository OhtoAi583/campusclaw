"""Run an isolated, clean-copy Compose acceptance without touching application data."""
import json
import os
from pathlib import Path
import secrets
import shutil
import socket
import subprocess
import tempfile
import urllib.request
import http.cookiejar

root = Path(__file__).resolve().parent.parent
with tempfile.TemporaryDirectory(prefix="campusclaw-smoke-") as folder:
    work = Path(folder)
    paths = subprocess.check_output(["git", "ls-files", "--cached", "--others", "--exclude-standard", "-z"], cwd=root).decode().split("\0")
    for name in paths:
        if not name or not (root / name).is_file():
            continue
        target = work / name
        target.parent.mkdir(parents=True, exist_ok=True)
        shutil.copy2(root / name, target)
    with socket.socket() as probe:
        probe.bind(("127.0.0.1", 0))
        port = probe.getsockname()[1]
    env = {"APP_PORT": str(port), "DB_HOST": "db", "DB_NAME": "campusclaw", "DB_USER": "campusclaw"}
    for key in ("SESSION_SECRET", "JWT_SECRET", "DB_PASSWORD", "DB_ROOT_PASSWORD",
                "SEED_TEACHER_A_PASSWORD", "SEED_STUDENT_A1_PASSWORD", "SEED_STUDENT_B1_PASSWORD"):
        env[key] = secrets.token_hex(24)
    (work / ".env").write_text("\n".join(f"{k}={v}" for k, v in env.items()) + "\n")
    (work / ".env").chmod(0o600)
    project = "campusclaw-smoke-" + secrets.token_hex(4)
    command = ["docker", "compose", "-p", project, "--env-file", str(work / ".env")]
    def compose(*args, capture=False):
        return subprocess.run(command + list(args), cwd=work, check=True, text=True,
                              stdout=subprocess.PIPE if capture else None)
    base = f"http://127.0.0.1:{port}"
    client = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(http.cookiejar.CookieJar()))
    def request(path, data=None):
        req = urllib.request.Request(base + path, json.dumps(data).encode() if data else None,
                                     {"Content-Type": "application/json"})
        with client.open(req, timeout=15) as response:
            return json.load(response)
    try:
        compose("up", "--build", "-d", "--wait", "--wait-timeout", "180")
        assert request("/ready")["status"] == "ready"
        request("/api/login", {"username": "teacher_a", "password": env["SEED_TEACHER_A_PASSWORD"]})
        before = request("/api/materials")
        tools = request("/api/mcp/servers/demo-tools/tools")
        assert "word_count" in json.dumps(tools)
        compose("exec", "-T", "api", "sh", "-c", "test ! -f /app/.env && test -x /app/bin/mcp-demo && test -f /etc/ssl/certs/ca-certificates.crt")
        compose("down")
        compose("up", "-d", "--wait", "--wait-timeout", "180")
        request("/api/login", {"username": "teacher_a", "password": env["SEED_TEACHER_A_PASSWORD"]})
        after = request("/api/materials")
        assert before == after, "material data changed across restart"
        print("PASS clean-copy startup, readiness, login, MCP, image hygiene and volume persistence")
    finally:
        # Only this script's uniquely named disposable project is removed.
        compose("down", "-v", "--remove-orphans")
