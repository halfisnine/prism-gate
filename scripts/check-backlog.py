#!/usr/bin/env python3
"""Validate the current V3 task contract and coverage, not implementation success."""
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys
ROOT=Path(__file__).resolve().parents[1]
D=ROOT/'docs/issues'

def check():
    b=json.loads((D/'backlog.json').read_text())
    assert b['version']==3
    assert b['development'] in {'active','paused_by_user'}
    assert b['resume_requires_user_instruction'] == (b['development']=='paused_by_user')
    issues=b['issues']; by_id={i['id']:i for i in issues}
    assert len(issues)==15 and set(by_id)=={f'PG-{n:03}' for n in range(1,16)}
    all_ac={a['id']:i['id'] for i in issues for a in i['acceptance']}
    assert len(all_ac)==sum(len(i['acceptance']) for i in issues),'duplicate AC'
    states={'planned','implemented_pending_independent_acceptance','needs_fix','blocked_external','verified','verified_existing_baseline'}
    for i in issues:
        ident=i['id']
        assert i['status'] in states
        assert all(i[k] for k in ['goal','setup','verification','prototype','boundary'])
        assert len(i['dependencies'])==len(set(i['dependencies']))
        for dep in i['dependencies']:
            assert dep in by_id and dep<ident, f'{ident}: dependency must be an earlier task'
        expected=[f'{ident}-V3-AC{n:02}' for n in range(1,len(i['acceptance'])+1)]
        assert [a['id'] for a in i['acceptance']]==expected
        for ac in i['acceptance']:
            assert ac['expect'] and ac['evidence'] in {'existing_baseline','required'}
            assert ac['requires']==i['dependencies'], f'{ac["id"]}: hidden prerequisites'
            assert not re.search(r'PG-\d{3}-AC\d+',ac['expect']),'stale AC reference'
            for ref in re.findall(r'PG-\d{3}(?:-V3-AC\d+)?',ac['expect']):
                assert ref in by_id or ref in all_ac,f'{ident}: orphan reference {ref}'
        for h in i['handoffs']:
            assert h['owner'] in all_ac and all_ac[h['owner']]>ident,f'{ident}: invalid forward responsibility'
            assert h['reason']
    source=b['source_requirements']
    assert len(source)==144 and len({r['source'] for r in source})==144,'lost source requirement'
    source_ids={r['source'] for r in source}
    assert source_ids=={f'v2:PG-{n:03}-AC{k:02}' for n,count in enumerate([11,9,12,16,9,9,9,6,9,8,5,9,13,9,10],1) for k in range(1,count+1)}
    for r in source:
        assert re.fullmatch('[a-f0-9]{64}',r['sha256'])
        assert r['owners'] and len(r['owners'])==len(set(r['owners'])) and set(r['owners'])<=set(all_ac)
    digest=hashlib.sha256(json.dumps(source,ensure_ascii=False,sort_keys=True).encode()).hexdigest()
    assert digest==b['source_digest'],'source mapping changed without re-evaluation'
    # Compare provenance hashes if history is available; shallow CI still validates the complete manifest.
    historic=subprocess.run(['git','show',b['source_commit']+':docs/issues/backlog.json'],cwd=ROOT,capture_output=True,text=True)
    if historic.returncode==0:
        previous=json.loads(historic.stdout)
        original={'v2:'+ac:text for i in previous['issues'] for ac,text in zip(i['acceptance_ids'],i['acceptance'])}
        assert set(original)==source_ids
        for r in source:assert hashlib.sha256(original[r['source']].encode()).hexdigest()==r['sha256'],'source provenance changed'
    else:print('NOTE: source Git history unavailable; provenance digests not independently re-read.')
    prd=(ROOT/'PRD.md').read_text().split('## 8. 核心验收场景',1)[1].split('## 9.',1)[0]
    assert set(b['prd_acceptance'])==set(re.findall(r'^(\d+)\. ',prd,re.M))
    for refs in b['prd_acceptance'].values():assert refs and set(refs)<=set(all_ac)
    align=set(re.findall(r'^\| (D\d{2}) \|',(ROOT/'ALIGNMENT.md').read_text(),re.M))
    assert set(b['alignment'])==align
    assert set(b['prototype_pages'])=={'运行概览','渠道管理','Key 池','模型与报价','请求日志','草稿与发布','系统设置','系统状态'}
    for key in ['alignment','prototype_pages']:
        for refs in b[key].values():assert refs and set(refs)<=set(by_id)
    assert {p.stem for p in D.glob('PG-*.md')}==set(by_id)
    for name in ['migration.json','MIGRATION.md','clarifications.json','ACCEPTANCE_OWNERSHIP.md']:
        assert not (D/name).exists(),f'old execution file remains: {name}'
    result=subprocess.run([sys.executable,str(ROOT/'scripts/render-issues.py'),'--check'],cwd=ROOT,capture_output=True,text=True)
    assert result.returncode==0,result.stdout+result.stderr
    print(f'PASS: V3, 15 issues, {len(all_ac)} current ACs, 144/144 source ownership mappings, ordered dependencies, PRD41/alignment12/pages8, generated documents synchronized. Structure only; no implementation or semantic acceptance claim.')
if __name__=='__main__':
    try:check()
    except (AssertionError,KeyError,ValueError,OSError) as e:
        print('FAIL: '+str(e),file=sys.stderr);sys.exit(1)
