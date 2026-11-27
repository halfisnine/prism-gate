#!/usr/bin/env python3
"""PG-013: real two-process / isolated PostgreSQL / mock HTTP fault checks.

Uses only the project-owned prismgate-pg013-test container and its private seed
DSN. Creates/drops a fresh random database; never reads adjacent project state.
No paid providers, Nginx, cross-VPS or capacity claims.
"""
import concurrent.futures
import copy
import http.server
import json
import os
from pathlib import Path
import secrets
import signal
import socket
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request

ROOT = Path(__file__).resolve().parents[1]
CONTAINER = os.environ.get("PRISMGATE_TEST_POSTGRES_CONTAINER", "prismgate-pg013-test")
BINARY = ROOT / "build/dev/prismgate"
SEED = ROOT / ".dev/private/pg013/dsn"
ADMIN = "cluster-test-admin-" + "a" * 32
UP_A = "cluster-test-upstream-a-" + "b" * 32
UP_B = "cluster-test-upstream-b-" + "c" * 32


def require(condition, message):
    if not condition:
        raise AssertionError(message)


def port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def call(address, path, data=None, key=ADMIN, method=None, timeout=9):
    headers = {"Authorization": "Bearer " + key} if key else {}
    if data is not None:
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(address + path, data=None if data is None else json.dumps(data).encode(), headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=timeout) as response:
            return response.status, response.read(), dict(response.headers)
    except urllib.error.HTTPError as error:
        return error.code, error.read(), dict(error.headers)


def sql(database, statement):
    return subprocess.check_output(["docker", "exec", CONTAINER, "psql", "-X", "-U", "prismgate", "-d", database, "-v", "ON_ERROR_STOP=1", "-Atc", statement], stderr=subprocess.PIPE).decode().strip()


class Provider(http.server.BaseHTTPRequestHandler):
    calls = []
    responses = {}
    lock = threading.Lock()
    hold = threading.Event()
    entered = threading.Event()
    mode = "normal"

    def log_message(self, *_):
        pass

    def do_GET(self):
        key = self.headers.get("X-Api-Key") or self.headers.get("Authorization")
        with self.lock:
            self.calls.append({"key": key, "ip": self.headers.get("X-Real-IP"), "model": "tool-discovery", "previous": None})
        first = "after_id=" not in self.path
        if first:
            self.entered.set()
            self.hold.wait(20)
        body = {"data": [{"id": "native-page-one" if first else "native-page-two"}], "has_more": first, "last_id": "native-page-one" if first else "native-page-two"}
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(json.dumps(body).encode())

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))))
        key = self.headers.get("Authorization")
        with self.lock:
            self.calls.append({"key": key, "ip": self.headers.get("X-Real-IP"), "model": body.get("model"), "previous": body.get("previous_response_id")})
        if self.mode in ("quota", "hold-quota"):
            if self.mode == "hold-quota":
                self.entered.set()
                self.hold.wait(20)
            self.send_response(403)
            self.send_header("Content-Type", "application/json")
            self.end_headers()
            self.wfile.write(b'{"error":{"code":"insufficient_user_quota","message":"Insufficient user quota, remaining quota: $0.12"}}')
            return
        if body.get("stream"):
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.end_headers()
            self.wfile.write(b'data: {"choices":[{"delta":{"content":"first"}}]}\n\n')
            self.wfile.flush()
            self.entered.set()
            self.hold.wait(20)
            self.wfile.write(b'data: [DONE]\n\n')
            self.wfile.flush()
            return
        if self.mode == "hold-json":
            self.entered.set()
            self.hold.wait(20)
        if self.path.endswith("/responses"):
            previous = body.get("previous_response_id")
            if previous:
                require(self.responses.get(previous) == key, "continuation changed downstream Key")
            response_id = "resp_" + secrets.token_hex(12)
            self.responses[response_id] = key
            response = {"id": response_id, "object": "response", "status": "completed", "output": []}
        else:
            response = {"choices": [{"message": {"content": "OK"}}]}
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(json.dumps(response).encode())


class ContainerProcess:
    """Small Popen-compatible adapter for the same fault scenarios in an image."""
    def __init__(self, image, folder, config_path, log, uid, gid):
        self.log = log
        self.id = subprocess.check_output(["docker", "run", "-d", "--network=host", "--user", f"{uid}:{gid}", "--cpus=.75", "--memory=160m", "--memory-swap=160m", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges:true", "-v", f"{folder}:{folder}", image, "serve", "--config", str(config_path)], stderr=subprocess.PIPE).decode().strip()
    def save_log(self):
        result = subprocess.run(["docker", "logs", self.id], capture_output=True)
        self.log.write_bytes(result.stdout + result.stderr)
    def poll(self):
        state = json.loads(subprocess.check_output(["docker", "inspect", "--format", "{{json .State}}", self.id]))
        return None if state["Running"] else state["ExitCode"]
    def wait(self, timeout=None):
        result = subprocess.run(["docker", "wait", self.id], capture_output=True, timeout=timeout, check=True)
        self.save_log()
        return int(result.stdout)
    def send_signal(self, sig):
        subprocess.run(["docker", "kill", "--signal", signal.Signals(sig).name, self.id], stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, check=True)
    def terminate(self): self.send_signal(signal.SIGTERM)
    def kill(self): self.send_signal(signal.SIGKILL)
    def remove(self):
        self.save_log()
        subprocess.run(["docker", "rm", "-f", self.id], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def main():
    require(BINARY.is_file(), "build the real service first")
    seed = urllib.parse.urlsplit(SEED.read_text().strip())
    require(seed.hostname == "127.0.0.1" and seed.port == 15438, "requires the project-owned loopback test PostgreSQL")
    database = "prismgate_smoke_" + secrets.token_hex(8)
    sql("prismgate", "CREATE DATABASE " + database)
    provider = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Provider)
    threading.Thread(target=provider.serve_forever, daemon=True).start()
    children, logs = [], []
    paused = False
    artifacts = ROOT / ".dev/private/pg013"
    cluster_image = os.environ.get("PRISMGATE_TEST_CLUSTER_IMAGE")
    uid, gid = (10001, 10001) if os.geteuid() == 0 else (os.getuid(), os.getgid())
    evidence = {"kind": "same-host-two-container-real-postgres-mock-http" if cluster_image else "same-host-two-process-real-postgres-mock-http", "image": cluster_image, "checks": []}
    with tempfile.TemporaryDirectory(prefix="cluster-smoke-", dir=ROOT / ".dev/private") as temp:
        folder = Path(temp)
        if cluster_image: folder.chmod(0o755)
        dsn = urllib.parse.urlunsplit(seed._replace(path="/" + database))
        master = secrets.token_bytes(32)
        configs = {}

        def config(name, epoch=1, next_credentials=False):
            directory = folder / name
            directory.mkdir(exist_ok=True)
            (directory / "master.key").write_bytes(master)
            (directory / "master.key").chmod(0o600)
            dsn_file = directory / "dsn"
            dsn_file.write_text(dsn)
            dsn_file.chmod(0o600)
            values = [ADMIN, UP_A, UP_B]
            if next_credentials:
                values = ["next-" + value for value in values]
            value = {"server": {"listen": f"127.0.0.1:{port()}"}, "storage": {"driver": "postgres", "data_dir": str(directory), "dsn_file": str(dsn_file)}, "auth": {"admin_key": values[0], "upstream_keys": [{"id": "upstream-a", "value": values[1]}, {"id": "upstream-b", "value": values[2]}]}, "cluster": {"id": "cluster-smoke", "instance_id": name, "auth_epoch": epoch}, "shutdown": {"drain_timeout": "3s", "log_flush_timeout": "1s"}}
            path = directory / "config.json"
            path.write_text(json.dumps(value))
            path.chmod(0o600)
            if cluster_image:
                directory.chmod(0o700)
                if os.geteuid() == 0:
                    for item in [directory, path, dsn_file, directory / "master.key"]: os.chown(item, uid, gid)
            configs[name] = (path, value)
            return path, value

        def start(name):
            path, value = configs[name]
            log = folder / (name + ".log")
            if cluster_image:
                log.touch(mode=0o600)
                process = ContainerProcess(cluster_image, folder, path, log, uid, gid)
            else:
                out = log.open("ab")
                process = subprocess.Popen([str(BINARY), "serve", "--config", str(path)], stdout=out, stderr=out)
                out.close()
            children.append(process)
            logs.append(log)
            return process, "http://" + value["server"]["listen"]

        def wait(address, expected=200, path="/readyz"):
            deadline = time.monotonic() + 12
            while time.monotonic() < deadline:
                try:
                    if call(address, path, key=None)[0] == expected:
                        return
                except (OSError, urllib.error.URLError):
                    pass
                time.sleep(0.04)
            raise AssertionError("node did not reach expected readiness")

        def admin(address, path, data=None, key=ADMIN, method=None, want=200):
            code, raw, _ = call(address, "/api/admin/" + path, data, key, method)
            require(code == want, f"management {path} returned {code}, expected {want}")
            return json.loads(raw).get("data")

        def cli(command, name="ops", expected=1, extra=(), ok=True):
            path, _ = configs[name]
            result = subprocess.run([str(BINARY), command, "--config", str(path), "--expected-auth-epoch", str(expected), *extra], capture_output=True)
            require((result.returncode == 0) == ok, "unexpected local cluster CLI outcome")
            require(dsn.encode() not in result.stdout + result.stderr, "CLI exposed DSN")
            return result

        def mark(name):
            evidence["checks"].append(name)

        try:
            config("node-a")
            config("node-b")
            config("ops")
            a, address_a = start("node-a")
            b, address_b = start("node-b")
            wait(address_a)
            wait(address_b)
            mark("concurrent-start-migration-and-registration")
            d = admin(address_a, "draft")
            protocols = ["openai_chat", "openai_responses"]
            d = admin(address_a, "channels", {"draft_revision": d["revision"], "name": "cluster-channel", "adapter": "newapi", "base_url": f"http://127.0.0.1:{provider.server_port}", "enabled": True, "protocols": protocols, "timeouts": {}, "error_rules": []})
            ch = d["config"]["channels"][0]["id"]
            imported = admin(address_b, "keys/import", {"draft_revision": d["revision"], "channel_id": ch, "format": "lines", "content": "cluster-provider-a\ncluster-provider-b"})
            keys = [item["key_id"] for item in imported["items"]]
            d = admin(address_a, "draft")
            d = admin(address_a, "models", {"draft_revision": d["revision"], "public_name": "cluster-public", "channel_id": ch, "protocols": protocols, "routing_strategy": "round_robin", "routes": [{"target_route_id": "", "downstream_name": "cluster-native", "enabled": True, "weight": 1}], "price": {"billing_type": "token", "input_usd_per_million": "2", "output_usd_per_million": "10", "cache_read_usd_per_million": "0.2", "cache_write_usd_per_million": "2.5", "usd_per_request": None, "free_confirmed": False}})
            admin(address_b, "draft/publish", {"expected_draft_revision": d["revision"], "expected_active_version": 1, "note": "cluster smoke"})
            pa = call(address_a, "/api/pricing", key=None)
            pb = call(address_b, "/api/pricing", key=None)
            require(pa[0] == pb[0] == 200 and pa[1] == pb[1], "cross-node pricing drift")
            states = admin(address_a, "keys")["items"]
            key_a = next(k for k in states if k["id"] == keys[0])
            admin(address_a, "keys/state", {"enabled": False, "items": [{"key_id": key_a["id"], "expected_revision": key_a["state_revision"]}]})
            before = len(Provider.calls)
            for _ in range(3):
                require(call(address_b, "/v1/chat/completions", {"model": "cluster-public"}, UP_A)[0] == 200, "node B rejected healthy Key")
            require(all(c["key"] == "Bearer cluster-provider-b" for c in Provider.calls[before:]), "node B reused disabled Key")
            admin(address_b, "keys/state", {"enabled": True, "items": [{"key_id": keys[0], "expected_revision": key_a["state_revision"] + 1}]})
            before = len(Provider.calls)
            for _ in range(4):
                require(call(address_a, "/v1/chat/completions", {"model": "cluster-public"}, UP_A)[0] == 200, "node A rejected recovered Key")
            require(any(c["key"] == "Bearer cluster-provider-a" for c in Provider.calls[before:]), "stale disabled cache blocked recovery")
            mark("cross-node-disable-enable-and-current-state")
            created = call(address_a, "/v1/responses", {"model": "cluster-public", "input": "hello"}, UP_A)
            require(created[0] == 200, "response create failed")
            response_id = json.loads(created[1])["id"]
            original_key = Provider.responses[response_id]
            continued = call(address_b, "/v1/responses", {"model": "cluster-public", "previous_response_id": response_id}, UP_A)
            require(continued[0] == 200 and Provider.calls[-1]["key"] == original_key, "cross-node continuation changed identity")
            b.terminate()
            b.wait(8)
            b, address_b = start("node-b")
            wait(address_b)
            require(call(address_b, "/v1/responses", {"model": "cluster-public", "previous_response_id": response_id}, UP_A)[0] == 200, "restarted node lost affinity")
            mark("responses-other-node-and-restart")
            # Committed Chat stream can finish while the primary is unavailable.
            Provider.entered.clear()
            Provider.hold.clear()
            req = urllib.request.Request(address_a + "/v1/chat/completions", data=b'{"model":"cluster-public","stream":true}', headers={"Authorization": "Bearer " + UP_A, "Content-Type": "application/json"})
            with urllib.request.urlopen(req, timeout=12) as stream:
                require(stream.status == 200 and b"first" in stream.readline(), "stream did not commit")
                subprocess.run(["docker", "pause", CONTAINER], check=True, stdout=subprocess.DEVNULL)
                paused = True
                before = len(Provider.calls)
                require(call(address_b, "/v1/chat/completions", {"model": "cluster-public"}, UP_A)[0] == 503, "database outage accepted new inference")
                require(len(Provider.calls) == before, "database outage called provider")
                Provider.hold.set()
                require(b"[DONE]" in stream.read(), "committed stream failed to drain")
            subprocess.run(["docker", "unpause", CONTAINER], check=True, stdout=subprocess.DEVNULL)
            paused = False
            wait(address_a)
            wait(address_b)
            mark("database-outage-stops-new-work-committed-stream-drains")
            # A new Responses ID cannot escape a failed association commit.
            Provider.mode = "hold-json"
            Provider.entered.clear()
            Provider.hold.clear()
            with concurrent.futures.ThreadPoolExecutor(max_workers=1) as pool:
                future = pool.submit(call, address_a, "/v1/responses", {"model": "cluster-public", "input": "save failure"}, UP_A)
                require(Provider.entered.wait(5), "response did not reach provider")
                subprocess.run(["docker", "pause", CONTAINER], check=True, stdout=subprocess.DEVNULL)
                paused = True
                Provider.hold.set()
                code, body, _ = future.result(timeout=12)
                require(code == 409 and b'"id":' not in body and b"resp_" not in body, "unpersisted response ID escaped")
            subprocess.run(["docker", "unpause", CONTAINER], check=True, stdout=subprocess.DEVNULL)
            paused = False
            Provider.mode = "normal"
            wait(address_a)
            mark("association-commit-failure-hides-new-id")
            # Tools use draft-only identities and must participate in shared
            # maintenance and resource retention at EVERY paginated HTTP send.
            d = admin(address_b, "draft")
            tool_network = {"enabled": True, "headers": ["X-Real-IP"], "addresses": ["192.0.2.90"]}
            tool_channel = {"name": "draft-only-tools", "adapter": "newapi", "base_url": f"http://127.0.0.1:{provider.server_port}", "enabled": True, "protocols": ["anthropic_messages"], "timeouts": {}, "error_rules": [], "ip_rewrite": tool_network}
            d = admin(address_b, "channels", {"draft_revision": d["revision"], **tool_channel})
            tool_ch = d["config"]["channels"][-1]["id"]
            imported = admin(address_b, "keys/import", {"draft_revision": d["revision"], "channel_id": tool_ch, "format": "single", "content": "draft-only-tool-key"})
            tool_key = imported["items"][0]["key_id"]
            tool_revision = imported["draft_revision"]
            discover_data = {"draft_revision": tool_revision, "protocol": "anthropic_messages", "key_id": tool_key}
            Provider.entered.clear()
            Provider.hold.clear()
            with concurrent.futures.ThreadPoolExecutor(max_workers=1) as pool:
                future = pool.submit(call, address_a, "/api/admin/channels/" + tool_ch + "/discover-models", discover_data)
                require(Provider.entered.wait(5), "tool discovery first page missing")
                cli("cluster-maintenance", extra=("--enabled=true",))
                before = len(Provider.calls)
                require(call(address_b, "/api/admin/keys/" + tool_key + "/probe", {"draft_revision": tool_revision, "protocol": "anthropic_messages", "model": "native"})[0] >= 400, "maintenance admitted new probe")
                require(call(address_b, "/api/admin/channels/" + tool_ch + "/discover-models", discover_data)[0] >= 400, "maintenance admitted new discovery")
                Provider.hold.set()
                require(future.result(timeout=8)[0] >= 400 and len(Provider.calls) == before, "maintenance allowed discovery next page")
            cli("cluster-maintenance", extra=("--enabled=false",))
            Provider.entered.clear()
            Provider.hold.clear()
            with concurrent.futures.ThreadPoolExecutor(max_workers=1) as pool:
                future = pool.submit(call, address_a, "/api/admin/channels/" + tool_ch + "/discover-models", discover_data)
                require(Provider.entered.wait(5), "draft-only first page missing")
                require(Provider.calls[-1]["ip"] == "192.0.2.90", "draft tool did not own IP-X")
                retired = admin(address_b, "keys/" + tool_key, {"draft_revision": tool_revision}, method="DELETE")
                collected = admin(address_b, "resources/collect", {"draft_revision": retired["draft_revision"]})
                require(collected["secrets_released"] == 0, "in-flight draft-only tool secret released")
                require(sql(database, "SELECT count(*) FROM prismgate_config.ip_claims WHERE address='192.0.2.90'") == "1", "in-flight draft-only IP released")
                imported = admin(address_b, "keys/import", {"draft_revision": collected["draft_revision"], "channel_id": tool_ch, "format": "single", "content": "draft-only-new-key"})
                next_key = imported["items"][0]["key_id"]
                require(not next(k for k in admin(address_b, "keys?channel_id=" + tool_ch)["items"] if k["id"] == next_key)["bound_ip"], "new draft Key stole in-flight tool IP-X")
                before = len(Provider.calls)
                Provider.hold.set()
                require(future.result(timeout=8)[0] >= 400 and len(Provider.calls) == before, "retired tool continued next page")
            # Controlled expiry of a test-only grant demonstrates reclaim after
            # the persistent deadline, without claiming 120 elapsed seconds.
            sql(database, "UPDATE prismgate_config.tool_retention SET retain_until=1 WHERE key_id='" + tool_key + "'")
            d = admin(address_b, "draft")
            collected = admin(address_b, "resources/collect", {"draft_revision": d["revision"]})
            require(collected["secrets_released"] == 1, "expired draft-only secret not reclaimed")
            d = admin(address_b, "channels/" + tool_ch, {"draft_revision": collected["draft_revision"], **tool_channel}, method="PATCH")
            require(next(k for k in admin(address_b, "keys?channel_id=" + tool_ch)["items"] if k["id"] == next_key)["bound_ip"] == "192.0.2.90", "expired tool IP not reusable")
            mark("tools-every-page-maintenance-and-draft-only-retention-across-nodes")
            # Real process pause while old configuration and IP-X are in flight.
            d = admin(address_b, "draft")
            network = {"enabled": True, "headers": ["X-Real-IP"], "addresses": ["192.0.2.10", "192.0.2.11", "192.0.2.12"]}
            channel_input = {"name": "old-ip-channel", "adapter": "newapi", "base_url": f"http://127.0.0.1:{provider.server_port}", "enabled": True, "protocols": ["openai_chat"], "timeouts": {}, "error_rules": [], "ip_rewrite": network}
            d = admin(address_b, "channels", {"draft_revision": d["revision"], **channel_input})
            ip_ch = d["config"]["channels"][-1]["id"]
            imported = admin(address_b, "keys/import", {"draft_revision": d["revision"], "channel_id": ip_ch, "format": "lines", "content": "ip-provider-a\nip-provider-b"})
            ip_key = imported["items"][0]["key_id"]
            d = admin(address_b, "draft")
            d = admin(address_b, "models", {"draft_revision": d["revision"], "public_name": "old-ip-public", "channel_id": ip_ch, "protocols": ["openai_chat"], "routing_strategy": "round_robin", "routes": [{"target_route_id": "", "downstream_name": "old-ip-native", "enabled": True, "weight": 1}], "price": {"billing_type": "token", "input_usd_per_million": "2", "output_usd_per_million": "10", "cache_read_usd_per_million": "0", "cache_write_usd_per_million": "0", "usd_per_request": None, "free_confirmed": False}})
            active = admin(address_b, "runtime")["active_version_id"]
            old_version = admin(address_b, "draft/publish", {"expected_draft_revision": d["revision"], "expected_active_version": active})["version_id"]
            Provider.mode = "hold-quota"
            Provider.entered.clear()
            Provider.hold.clear()
            with concurrent.futures.ThreadPoolExecutor(max_workers=1) as pool:
                future = pool.submit(call, address_a, "/v1/chat/completions", {"model": "old-ip-public"}, UP_A, timeout=15)
                require(Provider.entered.wait(5), "old request did not reach provider")
                require(Provider.calls[-1]["ip"] == "192.0.2.10", "old request did not retain IP-X")
                a.send_signal(signal.SIGSTOP)
                try:
                    d = admin(address_b, "draft")
                    network["rebind_keys"] = [ip_key]
                    d = admin(address_b, "channels/" + ip_ch, {"draft_revision": d["revision"], **channel_input}, method="PATCH")
                    imported = admin(address_b, "keys/import", {"draft_revision": d["revision"], "channel_id": ip_ch, "format": "single", "content": "ip-provider-c"})
                    ip_c = imported["items"][0]["key_id"]
                    current_keys = admin(address_b, "keys?channel_id=" + ip_ch)["items"]
                    require(not next(k for k in current_keys if k["id"] == ip_c)["bound_ip"], "paused node IP-X was reused")
                    d = admin(address_b, "draft")
                    admin(address_b, "draft/publish", {"expected_draft_revision": d["revision"], "expected_active_version": old_version})
                    # Fault injection advances only this persisted authorization
                    # boundary; no claim that 960 real seconds elapsed.
                    sql(database, f"UPDATE prismgate_config.version_lifetimes SET retain_until=1 WHERE version_id={old_version}")
                    before = len(Provider.calls)
                    Provider.hold.set()
                finally:
                    a.send_signal(signal.SIGCONT)
                require(future.result(timeout=12)[0] == 503, "resumed node reused expired authorization")
                require(len(Provider.calls) == before, "resumed old request sent another attempt")
            Provider.mode = "normal"
            mark("paused-node-old-ip-not-reused-expired-authorization-not-retried")
            # Failure to load a newly published immutable snapshot must not fall
            # back to this node's prior active snapshot. Inject corrupt storage.
            d = admin(address_b, "draft")
            new_version = admin(address_b, "draft/publish", {"expected_draft_revision": d["revision"], "expected_active_version": admin(address_b, "runtime")["active_version_id"]})["version_id"]
            original_config = sql(database, f"SELECT config_json FROM prismgate_config.config_versions WHERE id={new_version}")
            sql(database, f"UPDATE prismgate_config.config_versions SET config_json='{{' WHERE id={new_version}")
            before = len(Provider.calls)
            require(call(address_a, "/v1/chat/completions", {"model": "cluster-public"}, UP_A)[0] == 503, "snapshot failure fell back to old configuration")
            require(len(Provider.calls) == before, "snapshot failure sent provider traffic")
            sql(database, "UPDATE prismgate_config.config_versions SET config_json='" + original_config.replace("'", "''") + f"' WHERE id={new_version}")
            wait(address_a)
            mark("new-snapshot-load-failure-stops-inference-and-recovers")
            cli("cluster-maintenance", extra=("--enabled=true",))
            wait(address_a, 503)
            wait(address_b, 503)
            deadline = time.monotonic() + 35
            runtime = admin(address_b, "runtime")
            while not runtime["cluster_status"]["maintenance"] and time.monotonic() < deadline:
                time.sleep(.2)
                runtime = admin(address_b, "runtime")
            require(runtime["cluster_status"]["maintenance"] and runtime["mode"] == "cluster", "real maintenance status missing")
            before = len(Provider.calls)
            require(call(address_a, "/v1/chat/completions", {"model": "cluster-public"}, UP_A)[0] == 503 and len(Provider.calls) == before, "maintenance sent a new attempt")
            a.terminate()
            b.terminate()
            a.wait(8)
            b.wait(8)
            config("ops-next", epoch=2, next_credentials=True)
            cli("cluster-rotate", extra=("--next-config", str(configs["ops-next"][0])), expected=0, ok=False)
            require(json.loads(cli("cluster-status").stdout)["auth_epoch"] == 1, "failed rotation changed epoch")
            cli("cluster-rotate", extra=("--next-config", str(configs["ops-next"][0])))
            require(json.loads(cli("cluster-status").stdout)["auth_epoch"] == 2, "rotation did not commit")
            # Bad deployment cannot overwrite the shared credential registration.
            config("bad-node", epoch=2, next_credentials=False)
            bad, _ = start("bad-node")
            require(bad.wait(12) != 0, "mismatched credential deployment started")
            for name in ("node-a", "node-b"):
                path, value = configs[name]
                value["cluster"]["auth_epoch"] = 2
                value["auth"] = copy.deepcopy(configs["ops-next"][1]["auth"])
                path.write_text(json.dumps(value))
            a, address_a = start("node-a")
            b, address_b = start("node-b")
            wait(address_a, 503)
            wait(address_b, 503)
            require(admin(address_a, "runtime", key="next-" + ADMIN)["cluster_status"]["identity_matches"], "corrected deployment still mismatched")
            cli("cluster-maintenance", name="ops-next", expected=2, extra=("--enabled=false",))
            wait(address_a)
            wait(address_b)
            require(call(address_b, "/v1/chat/completions", {"model": "cluster-public"}, "next-" + UP_A)[0] == 200, "new credentials unavailable")
            require(call(address_a, "/v1/chat/completions", {"model": "cluster-public"}, UP_A)[0] == 401, "old credential still accepted")
            require(call(address_b, "/v1/responses", {"model": "cluster-public", "previous_response_id": response_id}, "next-" + UP_A)[0] == 200, "credential rotation changed slot affinity")
            mark("maintenance-rotation-failed-deploy-recovery-and-stable-slot")
            for process in children:
                if isinstance(process, ContainerProcess): process.save_log()
            for log in logs:
                raw = log.read_bytes()
                require(dsn.encode() not in raw and seed.password.encode() not in raw, "service log exposed DSN or database password")
            evidence["result"] = "passed"
            (artifacts / ("cluster-image-smoke-result.json" if cluster_image else "cluster-smoke-result.json")).write_text(json.dumps(evidence, indent=2) + "\n")
            print("Cluster smoke passed: " + ", ".join(evidence["checks"]))
        except Exception:
            # Keep private diagnostics after TemporaryDirectory cleanup; never
            # print credential-bearing files or provider payloads to stdout.
            for index, log in enumerate(logs):
                target = artifacts / f"cluster-smoke-failure-{index}.log"
                target.write_bytes(log.read_bytes())
                target.chmod(0o600)
            raise
        finally:
            Provider.hold.set()
            if paused:
                subprocess.run(["docker", "unpause", CONTAINER], stdout=subprocess.DEVNULL, check=False)
            for process in children:
                if process.poll() is None:
                    process.send_signal(signal.SIGCONT)
                    process.terminate()
                    try:
                        process.wait(8)
                    except subprocess.TimeoutExpired:
                        process.kill()
                        process.wait()
                if isinstance(process, ContainerProcess): process.remove()
            provider.shutdown()
            provider.server_close()
            sql("prismgate", "DROP DATABASE " + database + " WITH (FORCE)")


if __name__ == "__main__":
    main()
