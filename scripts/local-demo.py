"""Start an isolated loopback-only demo. Secrets remain in .local-demo/.env."""
import argparse
import json
import os
from pathlib import Path
import secrets
import shlex
import subprocess

root = Path(__file__).resolve().parent.parent
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("action", choices=["up", "down", "status"])
parser.add_argument("--monitoring", action="store_true")
parser.add_argument("--build", action="store_true")
args = parser.parse_args()
folder = root / ".local-demo"
folder.mkdir(mode=0o700, exist_ok=True)
env_file = folder / ".env"
if not env_file.exists():
    env = {"APP_PORT": "18088", "DB_HOST": "db", "DB_NAME": "campusclaw", "DB_USER": "campusclaw"}
    for key in ("SESSION_SECRET", "JWT_SECRET", "DB_PASSWORD", "DB_ROOT_PASSWORD", "GRAFANA_PASSWORD"):
        env[key] = secrets.token_hex(24)
    for key in ("SEED_TEACHER_A_PASSWORD", "SEED_STUDENT_A1_PASSWORD", "SEED_STUDENT_B1_PASSWORD"):
        env[key] = "CampusDemo2026!"
    source = root / ".env"
    # Parse dotenv values as data; never execute the file as shell code.
    if source.exists():
        for line in source.read_text().splitlines():
            key, sep, value = line.partition("=")
            if sep and key.strip() in ("CHAT_API_BASE", "CHAT_API_KEY", "CHAT_MODEL", "CHAT_TIMEOUT_MS"):
                parsed = shlex.split(value, comments=True)
                if parsed:
                    env[key.strip()] = parsed[0]
    env_file.write_text("\n".join(f"{k}={v}" for k, v in env.items()) + "\n")
    env_file.chmod(0o600)
override = folder / "compose.yml"
override.write_text("services:\n  web:\n    ports: !override\n      - '127.0.0.1:18088:80'\n")
command = ["docker", "compose", "--project-directory", str(root), "-p", "campusclaw-local-demo",
           "--env-file", str(env_file), "-f", str(root / "docker-compose.yml")]
if args.monitoring:
    command += ["-f", str(root / "docker-compose.monitoring.yml")]
command += ["-f", str(override)]
if args.action == "up":
    command += ["up", "-d", "--wait", "--wait-timeout", "180"]
    if args.build:
        command += ["--build"]
elif args.action == "down":
    command += ["down"]
else:
    command += ["ps"]
subprocess.run(command, cwd=root, check=True)
if args.action == "up":
    print("Local demo: http://127.0.0.1:18088 (teacher_a / student_a1 / student_b1)")
    print("Demo-only password: CampusDemo2026!")
    print("Persistent data belongs to project campusclaw-local-demo; down keeps its volumes.")
