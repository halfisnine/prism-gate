#!/usr/bin/env python3
"""Read persistent request diagnostics from Prism Gate and Silvermoon; never replay inference."""
import argparse
import hashlib
import gzip
import json
import os
from pathlib import Path
import re
import sys
import urllib.error
import urllib.parse
import urllib.request

ID = re.compile(r"[A-Za-z0-9_.-]{1,128}\Z")

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None

class Source:
    def __init__(self, name, base, token_file, timeout):
        parsed = urllib.parse.urlsplit(base)
        if parsed.scheme not in ("http", "https") or not parsed.hostname or parsed.username or parsed.password or parsed.query or parsed.fragment:
            raise ValueError("Use an HTTP(S) base URL without embedded credentials, query or fragment")
        path = Path(token_file)
        if path.stat().st_mode & 0o077 or path.stat().st_size > 8192:
            raise ValueError("Credential files must be private (0600) and at most 8 KiB")
        token = path.read_text().strip()
        if token.startswith("{"):
            value = json.loads(token)
            token = value.get("prismgate_admin_key" if name == "prism" else "token", "")
        if not isinstance(token, str) or not token or "\n" in token or "\r" in token:
            raise ValueError("Credential file does not contain a usable token")
        self.name, self.base, self.token, self.timeout = name, base.rstrip("/"), token.removeprefix("Bearer "), timeout
        # Loopback/SSH endpoints stay direct, independent of ambient proxy variables.
        self.opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())

    def get(self, path, maximum=16 << 20):
        request = urllib.request.Request(self.base + path, headers={"Authorization": "Bearer " + self.token, "Accept-Encoding": "identity"})
        with self.opener.open(request, timeout=self.timeout) as response:
            raw = response.read(maximum + 1)
            if len(raw) > maximum:
                raise ValueError("Diagnostic response exceeds the bounded read limit")
            return raw

    def records(self, identifier):
        prefix = "/api/admin/diagnostics/" if self.name == "prism" else "/api/log/diagnostics/"
        result = json.loads(self.get(prefix + urllib.parse.quote(identifier, safe="")))
        return result["data"]["records"]

    def body(self, record, kind):
        identifier = urllib.parse.quote(record["request_id"], safe="")
        if self.name == "prism":
            path = "/api/admin/diagnostics/" + identifier + "/body?" + urllib.parse.urlencode({"attempt": record["attempt"], "kind": kind})
        else:
            path = "/api/log/diagnostics/" + identifier + "?body=1"
        raw = self.get(path, 8 << 20)
        expected = record[kind]
        if len(raw) != expected["original_bytes"] or hashlib.sha256(raw).hexdigest() != expected["sha256"]:
            raise ValueError("Downloaded diagnostic body failed length/checksum verification")
        return raw

def collect(sources, identifier, body_dir=None):
    pending = [(name, identifier) for name in sources]
    visited, seen = set(), set()
    result = {"input_id": identifier, "records": [], "unavailable": [], "errors": [], "bodies": []}
    while pending and len(visited) < 12:
        name, current = pending.pop(0)
        if (name, current) in visited or not ID.fullmatch(current):
            continue
        visited.add((name, current))
        source = sources[name]
        try:
            records = source.records(current)
        except urllib.error.HTTPError as error:
            item = {"source": name, "id": current, "http_status": error.code}
            result["unavailable" if error.code in (404, 410) else "errors"].append(item)
            continue
        except (OSError, ValueError, KeyError) as error:
            result["errors"].append({"source": name, "id": current, "error": type(error).__name__})
            continue
        for record in records:
            key = (name, record["request_id"], record.get("attempt", 0))
            if key in seen:
                continue
            seen.add(key)
            result["records"].append({**record, "source": name})
            related = [record.get("trace_id"), record.get("caller_request_id"), *record.get("peer_request_ids", [])]
            for other in sources:
                if other != name:
                    pending.extend((other, value) for value in related if isinstance(value, str) and ID.fullmatch(value))
            if body_dir is None:
                continue
            for kind in ("inbound", "outbound", "response"):
                if record.get(kind, {}).get("state") != "stored" or (name != "prism" and kind != "inbound"):
                    continue
                try:
                    raw = source.body(record, kind)
                    filename = f"{name}-{record['request_id']}-{record.get('attempt', 0)}-{kind}.bin"
                    if not ID.fullmatch(record["request_id"]):
                        raise ValueError("Invalid local request ID")
                    destination = body_dir / filename
                    fd = os.open(destination, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
                    with os.fdopen(fd, "wb") as output:
                        output.write(raw)
                    result["bodies"].append({"path": str(destination), "bytes": len(raw), "sha256": hashlib.sha256(raw).hexdigest()})
                except (OSError, ValueError, KeyError) as error:
                    result["errors"].append({"source": name, "id": record["request_id"], "body": kind, "error": type(error).__name__})
    result["query_limit_reached"] = any(item not in visited for item in pending)
    return result

def nginx_records(path, result):
    identifiers = {result["input_id"]}
    for record in result["records"]:
        identifiers.update(value for value in [record.get("request_id"), record.get("trace_id"), record.get("caller_request_id"), *record.get("peer_request_ids", [])] if isinstance(value, str))
    matches, read_bytes, unparsed = [], 0, 0
    for filename in sorted(path.parent.glob(path.name + "*")):
        if not filename.is_file():
            continue
        opener = gzip.open if filename.suffix == ".gz" else open
        with opener(filename, "rt", encoding="utf-8", errors="replace") as source:
            for line in source:
                read_bytes += len(line.encode("utf-8"))
                if read_bytes > 256 << 20:
                    return {"records": matches, "scan_limit_reached": True, "unparsed_lines": unparsed}
                try:
                    row = json.loads(line)
                    if row.get("trace_id") in identifiers or row.get("silvermoon_request_id") in identifiers:
                        matches.append(row)
                        if len(matches) >= 200:
                            return {"records": matches, "scan_limit_reached": True, "unparsed_lines": unparsed}
                except (ValueError, AttributeError):
                    unparsed += 1
    return {"records": matches, "scan_limit_reached": False, "unparsed_lines": unparsed}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("request_id")
    for name in ("prism", "silvermoon"):
        parser.add_argument("--" + name + "-url")
        parser.add_argument("--" + name + "-token-file")
    parser.add_argument("--nginx-log",type=Path,help="Optional local JSON nginx access log; also reads rotated and .gz files")
    parser.add_argument("--timeout", type=float, default=15)
    parser.add_argument("--body-dir", type=Path, help="Explicitly download full bodies to a private directory; existing files are never overwritten")
    args = parser.parse_args()
    if not ID.fullmatch(args.request_id) or not 0 < args.timeout <= 60:
        parser.error("Request ID or timeout is invalid")
    sources = {}
    try:
        for name in ("prism", "silvermoon"):
            base, token = getattr(args, name + "_url"), getattr(args, name + "_token_file")
            if bool(base) != bool(token):
                parser.error("Each source needs both its base URL and private token file")
            if base:
                sources[name] = Source(name, base, token, args.timeout)
        if not sources:
            parser.error("Configure at least one diagnostic source")
        if args.body_dir:
            args.body_dir.mkdir(mode=0o700, parents=True, exist_ok=True)
            if args.body_dir.stat().st_mode & 0o077:
                parser.error("Body output directory must be private (0700)")
        result = collect(sources, args.request_id, args.body_dir)
        if args.nginx_log:
            result["nginx"] = nginx_records(args.nginx_log, result)
    except (OSError, ValueError, KeyError):
        parser.error("Unable to initialize diagnostic reader; verify URLs and private credential files")
    print(json.dumps(result, ensure_ascii=False, indent=2))
    return 1 if result["errors"] or not result["records"] else 0

if __name__ == "__main__":
    sys.exit(main())
