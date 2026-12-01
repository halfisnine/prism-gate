#!/usr/bin/env python3
"""Run the real foundation binary with isolated test data, never production data."""
import json
import os
from pathlib import Path
import signal
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
TEST_ADMIN = "foundation-test-admin-" + "a" * 32


def interrupted(_signal, _frame):
    raise KeyboardInterrupt


def main():
    port = int(os.environ.get("PRISMGATE_UI_TEST_PORT", "4183"))
    if not 1 <= port <= 65535:
        raise SystemExit("Invalid PRISMGATE_UI_TEST_PORT")
    binary = ROOT / "build/dev/prismgate"
    if not binary.is_file():
        raise SystemExit("Build the service binary before running browser checks")
    private = ROOT / ".dev/private"
    private.mkdir(parents=True, exist_ok=True)
    signal.signal(signal.SIGTERM, interrupted)
    with tempfile.TemporaryDirectory(prefix="ui-test-", dir=private) as folder:
        config = Path(folder) / "config.json"
        config.write_text(json.dumps({
            "server": {"listen": f"127.0.0.1:{port}"},
            "auth": {
                "admin_key": TEST_ADMIN,
                "upstream_keys": [
                    {"id": "upstream-a", "value": "foundation-test-upstream-a-" + "b" * 32},
                    {"id": "upstream-b", "value": "foundation-test-upstream-b-" + "c" * 32},
                ],
            },
            "storage": {"driver": "sqlite", "data_dir": str(Path(folder) / "data")},
            # The full console suite activates 200 channels with quota regexes.
            "limits": {"snapshot_bytes": 128 << 20},
        }))
        config.chmod(0o600)
        child = subprocess.Popen([str(binary), "serve", "--config", str(config)])
        try:
            code = child.wait()
            if code:
                raise SystemExit(code)
        except KeyboardInterrupt:
            child.terminate()
            try:
                child.wait(timeout=10)
            except subprocess.TimeoutExpired:
                child.kill()
                child.wait()


if __name__ == "__main__":
    main()
