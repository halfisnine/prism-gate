#!/usr/bin/env python3
"""Exercise the built service as a process with disposable project-owned data."""
import json
from pathlib import Path
import secrets
import socket
import stat
import subprocess
import tempfile
import time
import urllib.error
import urllib.request

ROOT = Path(__file__).resolve().parents[1]
BINARY = ROOT / "build/dev/prismgate"


def run(*args):
    return subprocess.run([str(BINARY), *args], capture_output=True, timeout=10)


def main():
    private = ROOT / ".dev/private"
    private.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="process-test-", dir=private) as folder:
        directory = Path(folder)
        generated = directory / "generated.yaml"
        assert run("init-config", "--config", str(generated)).returncode == 0
        assert stat.S_IMODE(generated.stat().st_mode) == 0o600
        before = generated.read_bytes()
        assert run("init-config", "--config", str(generated)).returncode != 0
        assert generated.read_bytes() == before, "init-config overwrote credentials"
        with socket.socket() as listener:
            listener.bind(("127.0.0.1", 0))
            port = listener.getsockname()[1]
        admin, upstream_a, upstream_b = [secrets.token_urlsafe(32) for _ in range(3)]
        config = directory / "config.json"
        config.write_text(json.dumps({
            "server": {"listen": f"127.0.0.1:{port}"},
            "auth": {"admin_key": admin, "upstream_keys": [
                {"id": "upstream-a", "value": upstream_a},
                {"id": "upstream-b", "value": upstream_b},
            ]},
            "storage": {"driver": "sqlite", "data_dir": "data"},
        }))
        config.chmod(0o600)
        base = f"http://127.0.0.1:{port}"

        def get(path, key=None):
            req = urllib.request.Request(base + path)
            if key:
                req.add_header("Authorization", "Bearer " + key)
            try:
                with urllib.request.urlopen(req, timeout=2) as response:
                    return response.status, response.read()
            except urllib.error.HTTPError as error:
                return error.code, error.read()

        initial_master = None
        for restart in range(2):
            child = subprocess.Popen([str(BINARY), "serve", "--config", str(config)], stdout=subprocess.PIPE, stderr=subprocess.PIPE)
            try:
                deadline = time.monotonic() + 10
                while True:
                    if child.poll() is not None:
                        raise AssertionError("service exited before becoming live")
                    if run("healthcheck", "--config", str(config)).returncode == 0:
                        break
                    if time.monotonic() >= deadline:
                        raise AssertionError("service did not become live")
                    time.sleep(0.05)
                assert get("/healthz")[0] == 200
                assert get("/readyz")[0] == 200
                assert get("/api/admin/session")[0] == 401
                assert get("/api/admin/session", upstream_a)[0] == 401
                assert get("/v1/models", admin)[0] == 401
                status, body = get("/api/admin/draft", admin)
                assert status == 200
                draft = json.loads(body)["data"]
                assert draft["revision"] == 1 and draft["config"]["channels"] == []
                assert b"<html" in get("/admin/")[1]
                master = (directory / "data/master.key").read_bytes()
                if restart == 0:
                    initial_master = master
                    duplicate = run("serve", "--config", str(config))
                    assert duplicate.returncode != 0, "second SQLite process was accepted"
                    assert run("backup", "--config", str(config), "--output", str(directory / "live-backup")).returncode != 0
                    assert not (directory / "live-backup").exists()
                else:
                    assert master == initial_master, "master key changed on restart"
            finally:
                if child.poll() is None:
                    child.terminate()
                stdout, stderr = child.communicate(timeout=10)
                assert child.returncode == 0, "graceful shutdown failed"
                for key in (admin, upstream_a, upstream_b):
                    assert key.encode() not in stdout + stderr, "process log leaked bootstrap credential"
            assert not (directory / "data/health.sock").exists(), "health socket was not cleaned up"
            assert run("healthcheck", "--config", str(config)).returncode != 0
        backup = directory / "offline-backup"
        restored = directory / "restored"
        assert run("backup", "--config", str(config), "--output", str(backup), "--include-logs=true").returncode == 0
        assert run("restore", "--source", str(backup), "--destination", str(restored)).returncode == 0
        restored_config = restored / "config.yaml"
        child = subprocess.Popen([str(BINARY), "serve", "--config", str(restored_config)], stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        try:
            deadline = time.monotonic() + 10
            while run("healthcheck", "--config", str(restored_config)).returncode != 0:
                assert child.poll() is None and time.monotonic() < deadline, "restored service not healthy"
                time.sleep(.05)
            assert get("/readyz")[0] == 200
            assert json.loads(get("/api/admin/draft", admin)[1])["data"]["revision"] == 1
            assert (restored / "master.key").read_bytes() == initial_master
        finally:
            child.terminate()
            stdout, stderr = child.communicate(timeout=10)
            assert child.returncode == 0
            for key in (admin, upstream_a, upstream_b):
                assert key.encode() not in stdout + stderr
    print("Process smoke passed: exclusive init, health socket, authentication, embedded frontend, standalone lock, restart, SIGTERM and offline CLI backup/restore readiness.")


if __name__ == "__main__":
    main()
