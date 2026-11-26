#!/usr/bin/env python3
"""Check issue structure and traceability without spending model tokens."""
import json
import hashlib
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
    assert set(by_id) == {f"PG-{number:03}" for number in range(1, 16)}, "missing issue ID"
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
        assert item["title"] in body
        assert item["sections"], f"{ident}: missing functional sections"
        for section in item["sections"]:
            assert section["scope"] in body, f"{ident}: missing section scope"
            assert section["title"] in body, f"{ident}: missing section title"
        expected = [f"{ident}-AC{number:02}" for number in range(1, len(item["acceptance"]) + 1)]
        assert item["acceptance_ids"] == expected
        assert len(expected) >= 3, f"{ident}: missing acceptance criteria"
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
    migration = json.loads((DIRECTORY / "migration.json").read_text())
    clarification = json.loads((DIRECTORY / "clarifications.json").read_text())
    changes = {item["current_ac_id"]: item for item in clarification["changes"]}
    supplemental = clarification["additional_acceptance"]
    legacy_items = migration["items"]
    legacy_map = {item["legacy_id"]: item for item in legacy_items}
    assert len(legacy_items) == len(legacy_map) == 33, "lost/duplicate original issue"
    assert set(legacy_map) == {f"PG-{number:03}" for number in range(1, 34)}
    new_text = {ac: text for item in issues for ac, text in zip(item["acceptance_ids"], item["acceptance"])}
    sections = {section["legacy_id"]: section for item in issues for section in item["sections"]}
    assert sum(len(item["sections"]) for item in issues) == len(sections) == 33, "lost/duplicate functional scope"
    old_acs, mapped_acs = set(), set()
    migration_doc = (DIRECTORY / "MIGRATION.md").read_text()
    for entry in legacy_items:
        target = entry["new_id"]
        assert target in by_id
        section = sections[entry["legacy_id"]]
        assert section["title"] == entry["legacy_title"]
        assert section in by_id[target]["sections"]
        assert hashlib.sha256(section["scope"].encode()).hexdigest() == entry["normalized_scope_sha256"], "functional scope changed"
        assert section["acceptance_ids"] == [ac["new_id"] for ac in entry["acceptance"]]
        for ac in entry["acceptance"]:
            assert ac["old_id"] not in old_acs and ac["new_id"] not in mapped_acs, "non-unique AC migration"
            old_acs.add(ac["old_id"])
            mapped_acs.add(ac["new_id"])
            assert ac["new_id"] in new_text
            actual_digest = hashlib.sha256(new_text[ac["new_id"]].encode()).hexdigest()
            if actual_digest != ac["normalized_sha256"]:
                change = changes.get(ac["new_id"])
                assert change and change["legacy_ac_id"] == ac["old_id"], "untracked acceptance change"
                assert hashlib.sha256(change["original_text"].encode()).hexdigest() == ac["normalized_sha256"], "original requirement lost"
                assert new_text[ac["new_id"]] == change["revised_text"] and change["reason"]
                assert change["required_followups"] and set(change["required_followups"]) <= ac_ids, "missing production acceptance gate"
            assert f'| {ac["old_id"]} | [{ac["new_id"]}]' in migration_doc, "missing AC migration row"
    assert len(old_acs) == len(mapped_acs) == 142, "source requirement lost"
    assert not mapped_acs.intersection(supplemental) and mapped_acs | set(supplemental) == ac_ids, "untracked additional AC"
    for ac, text in supplemental.items():
        assert new_text[ac] == text, "production acceptance changed"
    for item in issues:
        order = {section["legacy_id"]: position for position, section in enumerate(item["sections"])}
        for legacy_id, position in order.items():
            for dependency in legacy_map[legacy_id]["legacy_dependencies"]:
                if dependency in order:
                    assert order[dependency] < position, f'{item["id"]}: internal section order violates dependency'
        required = {
            legacy_map[dependency]["new_id"]
            for entry in legacy_items if entry["new_id"] == item["id"]
            for dependency in entry["legacy_dependencies"]
        } - {item["id"]}
        assert set(item["dependencies"]) == required, f'{item["id"]}: merged dependency lost'
    print(f"PASS: {len(issues)} issues, {len(ac_ids)} execution ACs, 142/142 source requirements and 33/33 scopes preserved, dependency DAG, PRD 41/41, alignment 12/12, pages 8/8; structure only, not implementation acceptance.")


if __name__ == "__main__":
    try:
        check()
    except (AssertionError, KeyError, ValueError, OSError) as error:
        print(f"FAIL: {error}", file=sys.stderr)
        sys.exit(1)
