"""Local, read-only diagnostic reader tests; no inference endpoints or real credentials."""
import gzip
import hashlib
import http.server
import json
from pathlib import Path
import tempfile
import threading
import unittest
import urllib.error

import request_diagnostics as reader


class ReaderTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.root = Path(self.tmp.name)
        self.token = self.root / "token"
        self.token.write_text("fixture-admin")
        self.token.chmod(0o600)
        self.requests = []
        self.body = b'{"messages":[{"content":"fixture"}]}'
        self.record = {"request_id": "local-id", "trace_id": "trace-id", "attempt": 0,
                       "inbound": {"state": "stored", "original_bytes": len(self.body),
                                   "sha256": hashlib.sha256(self.body).hexdigest()}}
        owner = self

        class Handler(http.server.BaseHTTPRequestHandler):
            def log_message(self, *args):
                pass

            def do_GET(self):
                owner.requests.append((self.path, self.headers.get("Authorization")))
                if self.path == "/redirect":
                    self.send_response(302)
                    self.send_header("Location", "/must-not-follow")
                    self.end_headers()
                    return
                self.send_response(200)
                self.end_headers()
                if "/body?" in self.path:
                    self.wfile.write(owner.body)
                else:
                    self.wfile.write(json.dumps({"data": {"records": [owner.record]}}).encode())

        self.server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()
        self.base = "http://127.0.0.1:" + str(self.server.server_port)
        self.source = reader.Source("prism", self.base, self.token, 2)

    def tearDown(self):
        self.server.shutdown()
        self.server.server_close()
        self.thread.join()
        self.tmp.cleanup()

    def test_private_credentials_and_url_validation(self):
        self.token.chmod(0o644)
        with self.assertRaises(ValueError):
            reader.Source("prism", self.base, self.token, 2)
        self.token.chmod(0o600)
        for base in ("file:///tmp/a", "https://user:password@example.org", self.base + "?token=a"):
            with self.assertRaises(ValueError):
                reader.Source("prism", base, self.token, 2)

    def test_redirect_does_not_forward_credential(self):
        with self.assertRaises(urllib.error.HTTPError) as caught:
            self.source.get("/redirect")
        self.assertEqual(caught.exception.code, 302)
        self.assertEqual(self.requests, [("/redirect", "Bearer fixture-admin")])

    def test_response_limit(self):
        with self.assertRaises(ValueError):
            self.source.get("/large", 8)

    def test_body_requires_exact_length_and_checksum(self):
        self.assertEqual(self.source.body(self.record, "inbound"), self.body)
        self.record["inbound"]["sha256"] = "0" * 64
        with self.assertRaises(ValueError):
            self.source.body(self.record, "inbound")

    def test_collect_writes_private_files_without_overwrite(self):
        report = reader.collect({"prism": self.source}, "local-id", self.root)
        self.assertFalse(report["errors"])
        target = Path(report["bodies"][0]["path"])
        self.assertEqual(target.read_bytes(), self.body)
        self.assertEqual(target.stat().st_mode & 0o777, 0o600)
        target.write_bytes(b"must-survive")
        again = reader.collect({"prism": self.source}, "local-id", self.root)
        self.assertEqual(again["errors"][0]["error"], "FileExistsError")
        self.assertEqual(target.read_bytes(), b"must-survive")

    def test_related_queries_are_bounded_and_missing_is_explicit(self):
        class Source:
            def __init__(self):
                self.calls = 0

            def records(self, identifier):
                self.calls += 1
                return [{"request_id": identifier, "trace_id": "next-" + str(self.calls),
                         "peer_request_ids": ["other-" + str(self.calls)]}]

        a, b = Source(), Source()
        report = reader.collect({"prism": a, "silvermoon": b}, "start")
        self.assertLessEqual(a.calls + b.calls, 12)
        self.assertTrue(report["query_limit_reached"])
        class Missing:
            def records(self, identifier):
                raise urllib.error.HTTPError("http://fixture", 410, "expired", {}, None)
        report = reader.collect({"prism": Missing()}, "old")
        self.assertEqual(report["unavailable"][0]["http_status"], 410)
        self.assertEqual(report["records"], [])

    def test_nginx_rotation_gzip_and_exact_match(self):
        path = self.root / "access.jsonl"
        row = {"trace_id": "trace-id", "silvermoon_request_id": "silver-id", "status": 499}
        path.write_text('{"trace_id":"trace-id-longer"}\ninvalid\n')
        with gzip.open(str(path) + ".1.gz", "wt") as output:
            output.write(json.dumps(row) + "\n")
        result = reader.nginx_records(path, {"input_id": "local-id", "records": [self.record]})
        self.assertEqual(result["records"], [row])
        self.assertEqual(result["unparsed_lines"], 1)
        self.assertFalse(result["scan_limit_reached"])


if __name__ == "__main__":
    unittest.main()
