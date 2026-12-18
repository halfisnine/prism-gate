#!/usr/bin/env python3
"""Isolated nginx -> formal Silvermoon transport/diagnostics -> Prism Gate -> fake supplier validation.
Authentication and billing of the Silvermoon fixture are deliberately fixed test boundaries.
"""
import argparse
import gzip
import hashlib
import http.server
import importlib.util
import json
import os
from pathlib import Path
import signal
import socket
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
import uuid

ROOT = Path(__file__).resolve().parents[2]

def run(args, log, cwd=None, env=None):
    with log.open("ab") as output:
        subprocess.run(args, cwd=cwd, env=env, stdout=output, stderr=subprocess.STDOUT, check=True)

def wait_json(path, process):
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        if path.exists():
            return json.loads(path.read_text())
        if process.poll() is not None:
            raise RuntimeError("fixture exited before ready; inspect private artifact log")
        time.sleep(.05)
    raise TimeoutError("fixture startup did not complete")

def free_port():
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        return listener.getsockname()[1]

class Supplier(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    calls = []
    lock = threading.Lock()

    def log_message(self, *args):
        pass

    def do_POST(self):
        payload = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        mode = payload.get("fixture_mode", "normal")
        with self.lock:
            self.calls.append({"mode": mode, "model": payload["model"], "internal_headers_absent": not self.headers.get("X-Diagnostic-Trace-ID") and not self.headers.get("X-Silvermoon-Request-ID")})
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Connection", "close")
        self.end_headers()
        identifier = "fixture-provider-" + uuid.uuid4().hex
        try:
            self.wfile.write(b": keepalive\n\n")
            for delta in ({"role": "assistant"}, {"content": " "}):
                self.wfile.write(("data: " + json.dumps({"id": identifier, "object": "chat.completion.chunk", "model": "target-fixture", "choices": [{"index": 0, "delta": delta, "finish_reason": None}]}) + "\n\n").encode())
            self.wfile.flush()
            if mode == "cancel":
                # Keep the real network read pending until cancellation propagates.
                until = time.monotonic() + 3
                while time.monotonic() < until:
                    time.sleep(.05)
                    self.wfile.write(b": waiting\n\n")
                    self.wfile.flush()
            elif mode == "normal":
                self.wfile.write(("data: " + json.dumps({"id": identifier, "object": "chat.completion.chunk", "model": "target-fixture", "choices": [{"index": 0, "delta": {"content": "fixture-answer"}, "finish_reason": "stop"}], "usage": {"prompt_tokens": 3, "completion_tokens": 1}}) + "\n\ndata: [DONE]\n\n").encode())
                self.wfile.flush()
            # "abrupt" deliberately returns EOF without a protocol terminal.
        except (BrokenPipeError, ConnectionResetError):
            pass
        finally:
            self.close_connection = True

def build_fixture(repo, template, label, artifacts):
    source = Path(tempfile.mkdtemp(prefix="diagnostic-chain-", dir=repo / ".dev/private"))
    (source / "main.go").write_text(template.read_text())
    binary = source / label
    environment = dict(os.environ)
    environment["PRISMGATE_DEV_IMAGE_SOURCE" if label == "gateway" else "DEV_IMAGE_SOURCE"] = "official"
    run([str(repo / ".dev/run"), "go", "build", "-buildvcs=false", "-o", "/workspace/" + str(binary.relative_to(repo)), "./" + str(source.relative_to(repo))], artifacts / (label + "-build.log"), cwd=repo, env=environment)
    return binary

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--silvermoon-root", type=Path, required=True)
    parser.add_argument("--artifacts", type=Path, required=True)
    parser.add_argument("--browser-script", type=Path)
    args = parser.parse_args()
    artifacts = args.artifacts.resolve()
    artifacts.mkdir(mode=0o700, parents=True, exist_ok=True)
    if any(artifacts.iterdir()):
        parser.error("Use a new empty private artifact directory")
    supplier = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Supplier)
    threading.Thread(target=supplier.serve_forever, daemon=True).start()
    processes, files = [], []
    container = "diagnostic-chain-" + uuid.uuid4().hex[:12]
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    image = json.loads((ROOT / ".dev/diagnostics/images.lock.json").read_text())["nginx_linux_amd64"]
    try:
        gate_bin = build_fixture(ROOT, ROOT / ".dev/diagnostics/gateway_fixture.go.tmpl", "gateway", artifacts)
        silver_bin = build_fixture(args.silvermoon_root.resolve(), ROOT / ".dev/diagnostics/silvermoon_fixture.go.tmpl", "silvermoon", artifacts)
        for name, binary, parameters in [
            ("gateway", gate_bin, [str(artifacts / "gateway"), f"http://127.0.0.1:{supplier.server_port}"]),
            ("silvermoon", silver_bin, []),
        ]:
            if name == "silvermoon":
                parameters = [str(artifacts / "silvermoon"), gate["url"], gate["relay_key"]]
            state = artifacts / (name + "-state.json")
            output = (artifacts / (name + ".log")).open("wb")
            files.append(output)
            process = subprocess.Popen([str(binary), *parameters, str(state)], stdout=output, stderr=subprocess.STDOUT)
            processes.append(process)
            value = wait_json(state, process)
            if name == "gateway":
                gate = value
            else:
                silver = value
        port = free_port()
        evidence = artifacts / "nginx"
        evidence.mkdir(mode=0o700)
        config = (ROOT / ".dev/diagnostics/nginx.conf.template").read_text().replace("__PORT__", str(port)).replace("__SILVERMOON_PORT__", str(urllib.parse.urlsplit(silver["url"]).port))
        configuration = artifacts / "nginx.conf"
        configuration.write_text(config)
        mounts = ["--network", "host", "--mount", f"type=bind,source={configuration},target=/etc/nginx/nginx.conf,readonly", "--mount", f"type=bind,source={evidence},target=/evidence"]
        run(["docker", "run", "--rm", "--pull=never", *mounts, image, "nginx", "-t"], artifacts / "nginx-validation.log")
        run(["docker", "run", "-d", "--pull=never", "--name", container, "--cpus=0.5", "--memory=64m", *mounts, image], artifacts / "nginx-start.log")
        base = f"http://127.0.0.1:{port}"
        for _ in range(100):
            try:
                with opener.open(base + "/healthz", timeout=1) as response:
                    if response.status == 200:
                        break
            except OSError:
                time.sleep(.05)
        spec = importlib.util.spec_from_file_location("request_diagnostics", ROOT / "scripts/request_diagnostics.py")
        reader = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(reader)
        for name, value in (("prism", gate["admin_token"]), ("silvermoon", silver["admin_token"])):
            path = artifacts / (name + ".token")
            path.write_text(value)
            path.chmod(0o600)
        sources = {"prism": reader.Source("prism", gate["url"], artifacts / "prism.token", 5), "silvermoon": reader.Source("silvermoon", silver["url"], artifacts / "silvermoon.token", 5)}
        cases = []
        for mode in ("normal", "cancel", "abrupt"):
            body = json.dumps({"model": "public-fixture", "stream": True, "messages": [{"role": "system", "content": "isolated fixture text " * 70000}], "reasoning_effort": "xhigh", "stop": ["tail-marker"], "fixture_mode": mode}).encode()
            request = urllib.request.Request(base + "/v1/chat/completions", body, {"Authorization": "Bearer fixture-client", "Content-Type": "application/json", "X-Diagnostic-Trace-ID": "untrusted-external-trace"})
            response = opener.open(request, timeout=10)
            silver_id = response.headers.get("X-Oneapi-Request-Id")
            assert silver_id
            if mode == "cancel":
                assert response.readline().startswith(b"data:")
                response.close()
            else:
                text = response.read()
                response.close()
                assert (b"fixture-answer" in text) == (mode == "normal")
            deadline = time.monotonic() + 10
            while time.monotonic() < deadline:
                report = reader.collect(sources, silver_id)
                if any(r["source"] == "prism" and r["attempt"] == 0 for r in report["records"]) and any(r["source"] == "silvermoon" for r in report["records"]):
                    break
                time.sleep(.1)
            assert not report["errors"], report["errors"]
            silver_record = next(r for r in report["records"] if r["source"] == "silvermoon")
            prism_records = [r for r in report["records"] if r["source"] == "prism"]
            assert silver_record["trace_id"] != "untrusted-external-trace"
            assert all(r["trace_id"] == silver_record["trace_id"] for r in prism_records)
            assert silver_record["peer_request_ids"]
            if mode != "normal":
                assert silver_record["inbound"]["state"] == "stored"
                assert any(r["outbound"]["state"] == "stored" for r in prism_records)
                original = sources["silvermoon"].body(silver_record, "inbound")
                assert original == body
                assert json.loads(original)["stop"] == ["tail-marker"]
            if mode == "normal":
                assert silver_record["end_reason"] == "success"
                assert silver_record["effective_events"] > 0
            elif mode == "abrupt":
                assert silver_record["end_reason"] == "missing_terminal"
                assert any(r["end_reason"] == "missing_terminal" for r in prism_records)
            else:
                assert silver_record["end_reason"] != "success"
                assert any(r["end_reason"] != "success" for r in prism_records)
            report["nginx"] = reader.nginx_records(evidence / "access.jsonl", report)
            assert report["nginx"]["records"]
            (artifacts / (mode + "-diagnostics.json")).write_text(json.dumps(report, ensure_ascii=False, indent=2))
            cases.append({"mode": mode, "silvermoon_id": silver_id, "trace_id": silver_record["trace_id"], "prism_id": silver_record["peer_request_ids"][0], "original_bytes": len(body), "records": len(report["records"]), "nginx_records": len(report["nginx"]["records"]), "end_reason": silver_record["end_reason"]})
        assert all(call["internal_headers_absent"] and call["model"] == "target-fixture" for call in Supplier.calls)
        assert len(Supplier.calls) == 3, Supplier.calls
        result = {"passed": True, "cases": cases, "supplier_calls": Supplier.calls, "paid_calls": 0, "nginx_image": image, "boundary": "formal transport, SSE and persistence; fixed Silvermoon fixture authentication, no billing settlement"}
        (artifacts / "summary.json").write_text(json.dumps(result, ensure_ascii=False, indent=2))
        if args.browser_script:
            run(["node", str(args.browser_script), str(artifacts)], artifacts / "browser.log", cwd=ROOT / "web")
        print(json.dumps(result, ensure_ascii=False))
    finally:
        subprocess.run(["docker", "rm", "-f", container], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        for process in reversed(processes):
            if process.poll() is None:
                process.send_signal(signal.SIGTERM)
                try:
                    process.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    process.kill()
                    process.wait()
        for output in files:
            output.close()
        supplier.shutdown()

if __name__ == "__main__":
    main()
