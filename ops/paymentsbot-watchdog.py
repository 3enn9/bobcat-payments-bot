#!/usr/bin/env python3
"""Notify the PaymentsBot owner when the app stays unavailable or recovers."""

import json
import os
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path


ROOT = Path("/root/bobcat-payments-bot")
STATE_DIR = Path("/var/lib/paymentsbot-watchdog")
STATE_FILE = STATE_DIR / "state.json"
CONTAINER = "bobcat-payments-bot-app-1"
DEFAULT_CHAT_ID = "877804669"
FAILURE_GRACE_SECONDS = 50


def load_app_env():
    env = {}
    try:
        result = subprocess.run(
            ["docker", "inspect", CONTAINER],
            capture_output=True,
            text=True,
            timeout=15,
        )
        if result.returncode == 0:
            details = json.loads(result.stdout)[0]
            for value in details.get("Config", {}).get("Env", []):
                key, separator, val = value.partition("=")
                if separator:
                    env[key] = val
    except (OSError, subprocess.TimeoutExpired, IndexError, json.JSONDecodeError):
        pass

    if not env.get("BOT_TOKEN"):
        env.update(parse_env_file(ROOT / ".env"))
    return env


def parse_env_file(path):
    env = {}
    try:
        for line in path.read_text().splitlines():
            line = line.strip()
            if not line or line.startswith("#") or "=" not in line:
                continue
            key, value = line.split("=", 1)
            value = value.strip()
            if len(value) >= 2 and value[0] == value[-1] and value[0] in "\"'":
                value = value[1:-1]
            env[key.strip()] = value
    except OSError:
        pass
    return env


def app_state():
    try:
        result = subprocess.run(
            ["docker", "inspect", CONTAINER],
            capture_output=True,
            text=True,
            timeout=15,
        )
    except (OSError, subprocess.TimeoutExpired):
        return {"status": "down", "container_id": None, "restart_count": None}
    if result.returncode != 0:
        return {"status": "down", "container_id": None, "restart_count": None}
    try:
        details = json.loads(result.stdout)[0]
        state = details.get("State", {})
    except (IndexError, json.JSONDecodeError):
        return {"status": "down", "container_id": None, "restart_count": None}
    snapshot = {
        "container_id": details.get("Id"),
        "restart_count": details.get("RestartCount"),
    }
    if state.get("Status") != "running":
        return {**snapshot, "status": "down"}
    health = state.get("Health", {}).get("Status")
    if health == "unhealthy":
        return {**snapshot, "status": "down"}
    if health == "healthy":
        return {**snapshot, "status": "up"}
    return {**snapshot, "status": "starting"}


def read_state():
    try:
        return json.loads(STATE_FILE.read_text())
    except (OSError, json.JSONDecodeError):
        return {}


def write_state(state):
    STATE_DIR.mkdir(mode=0o700, parents=True, exist_ok=True)
    fd, temporary = tempfile.mkstemp(dir=STATE_DIR, prefix="state-")
    try:
        with os.fdopen(fd, "w") as stream:
            json.dump(state, stream)
            stream.flush()
            os.fsync(stream.fileno())
        os.chmod(temporary, 0o600)
        os.replace(temporary, STATE_FILE)
    finally:
        if os.path.exists(temporary):
            os.unlink(temporary)


def send_alert(message):
    env = load_app_env()
    token = env.get("BOT_TOKEN", "").strip()
    if not token:
        print("watchdog: BOT_TOKEN is unavailable; cannot send Telegram alert", file=sys.stderr)
        return False
    chat_id = env.get("SERVER_ALERT_CHAT_ID", env.get("CHAT_ID", DEFAULT_CHAT_ID)).strip()
    payload = urllib.parse.urlencode({"chat_id": chat_id, "text": message}).encode()
    request = urllib.request.Request(
        f"https://api.telegram.org/bot{token}/sendMessage",
        data=payload,
        headers={"Content-Type": "application/x-www-form-urlencoded"},
        method="POST",
    )
    try:
        with urllib.request.urlopen(request, timeout=15) as response:
            result = json.loads(response.read())
        if not result.get("ok"):
            print("watchdog: Telegram rejected alert", file=sys.stderr)
            return False
        return True
    except (OSError, urllib.error.URLError, json.JSONDecodeError) as error:
        print(f"watchdog: Telegram alert failed: {error}", file=sys.stderr)
        return False


def main():
    snapshot = app_state()
    current = snapshot["status"]
    metadata = {
        "container_id": snapshot["container_id"],
        "restart_count": snapshot["restart_count"],
    }
    state = read_state()
    previous = state.get("status")
    same_container = state.get("container_id") == snapshot["container_id"]
    previous_restarts = state.get("restart_count")
    current_restarts = snapshot["restart_count"]

    if (
        same_container
        and previous_restarts is not None
        and current_restarts is not None
        and current_restarts > previous_restarts
    ):
        message = (
            "⚠️ PaymentsBot аварийно перезапустился "
            f"({current_restarts - previous_restarts} раз). Текущий статус: {current}."
        )
        if not send_alert(message):
            return 1
        state["restart_count"] = current_restarts
        state["container_id"] = snapshot["container_id"]
        write_state(state)

    if current == "up":
        if previous == "down":
            if not send_alert("✅ PaymentsBot снова работает."):
                return 1
        write_state({"status": "up", **metadata})
        return 0

    if current == "starting":
        if previous == "down":
            return 0
        write_state({"status": previous or "up", **metadata})
        return 0

    if previous == "down":
        return 0

    now = int(time.time())
    pending_since = state.get("pending_failure_since")
    if pending_since is None:
        write_state({
            "status": previous or "up",
            "pending_failure_since": now,
            **metadata,
        })
        return 0
    if now - int(pending_since) < FAILURE_GRACE_SECONDS:
        return 0

    message = "⚠️ PaymentsBot не отвечает: приложение остановлено или не проходит проверку здоровья на VPS."
    if send_alert(message):
        write_state({"status": "down", **metadata})
        return 0
    return 1


if __name__ == "__main__":
    raise SystemExit(main())
