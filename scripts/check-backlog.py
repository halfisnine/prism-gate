#!/usr/bin/env python3
"""Check issue structure and traceability without spending model tokens."""
import json
from pathlib import Path
import re
import sys

ROOT = Path(__file__).resolve().parents[1]
DIRECTORY = ROOT / "docs/issues"


def check():
    data = json.loads((DIRECTORY / "backlog.json").read_text())
    issues = data["issues"]
    by_id = {item["id"]: item for item in issues}
    assert len(issues) == len(by_id), "duplicate issue ID"
    assert set(by_id) == {f"PG-{number:03}" for number in range(1, 34)}, "missing issue ID"
    ac_ids = set()
    index = (DIRECTORY / "README.md").read_text()
    coverage = (DIRECTORY / "COVERAGE.md").read_text()
    statuses = {"planned", "implemented_pending_independent_acceptance", "needs_fix", "blocked_external", "verified"}
    for item in issues:
        ident = item["id"]
        assert re.fullmatch(r"PG-\d{3}", ident)
        assert item["status"] in statuses, f"{ident}: invalid status"
        assert item["phase"] in range(1, 6), f"{ident}: invalid phase"
        assert item["file"] == ident + ".md", f"{ident}: invalid filename"
        body = (DIRECTORY / item["file"]).read_text()
        assert f"[{ident}]({item['file']})" in index, f"{ident}: index missing"
        assert item["scope"] in body and item["title"] in body
        expected = [f"{ident}-AC{number:02}" for number in range(1, len(item["acceptance"]) + 1)]
        assert item["acceptance_ids"] == expected
        assert 3 <= len(expected) <= 6, f"{ident}: unsuitable acceptance granularity"
        assert not ac_ids.intersection(expected), "duplicate AC"
        ac_ids.update(expected)
        for ac, text in zip(expected, item["acceptance"]):
            assert f"**{ac}** {text}" in body, f"{ac}: body/manifest mismatch"
        for dependency in item["dependencies"]:
            assert dependency in by_id and dependency != ident, f"{ident}: invalid dependency"
            assert dependency in body, f"{ident}: body missing dependency"
            assert by_id[dependency]["phase"] <= item["phase"], f"{ident}: forward milestone dependency"
    visited, visiting = set(), set()

    def visit(ident):
        assert ident not in visiting, f"dependency cycle at {ident}"
        if ident in visited:
            return
        visiting.add(ident)
        for dependency in by_id[ident]["dependencies"]:
            visit(dependency)
        visiting.remove(ident)
        visited.add(ident)

    for ident in by_id:
        visit(ident)
    prd = (ROOT / "PRD.md").read_text().split("## 8. 核心验收场景", 1)[1].split("## 9.", 1)[0]
    source_scenarios = re.findall(r"^(\d+)\. ", prd, flags=re.MULTILINE)
    assert len(source_scenarios) == len(set(source_scenarios)), "duplicate PRD scenario"
    assert set(data["prd_acceptance"]) == set(source_scenarios), "PRD source/matrix mismatch"
    alignment = (ROOT / "ALIGNMENT.md").read_text()
    source_differences = set(re.findall(r"^\| (D\d{2}) \|", alignment, flags=re.MULTILINE))
    assert set(data["alignment"]) == source_differences, "alignment source/matrix mismatch"
    assert set(data["prototype_pages"]) == {"运行概览", "渠道管理", "Key 池", "模型与报价", "请求日志", "草稿与发布", "系统设置", "系统状态"}
    for criterion, refs in data["prd_acceptance"].items():
        assert refs and set(refs) <= ac_ids, f"PRD {criterion}: invalid AC"
        assert f"| {criterion} |" in coverage
        for ref in refs:
            assert ref in coverage, f"PRD {criterion}: missing coverage reference"
    for key in ("alignment", "prototype_pages"):
        for name, refs in data[key].items():
            assert refs and set(refs) <= set(by_id), f"{name}: invalid issue reference"
            assert name in coverage
    actual = {p.stem for p in DIRECTORY.glob("PG-*.md")}
    assert actual == set(by_id), "orphan or missing issue file"
    print(f"PASS: {len(issues)} issues, {len(ac_ids)} ACs, dependency DAG, PRD 41/41, alignment 12/12, pages 8/8; structure only, not implementation acceptance.")


if __name__ == "__main__":
    try:
        check()
    except (AssertionError, KeyError, ValueError, OSError) as error:
        print(f"FAIL: {error}", file=sys.stderr)
        sys.exit(1)
