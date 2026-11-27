#!/usr/bin/env python3
"""PG-014 reproducible limited-container experiment, not a low-RAM VPS claim.
Runs only project binaries/fixtures; no paid upstream and no other app mutation.
"""
import concurrent.futures
import hashlib
import http.server
import json
import math
import os
from pathlib import Path
import shutil
import socket
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.request

ROOT=Path(__file__).resolve().parents[1]
OUT=ROOT/'docs/evidence/artifacts/pg014'
PRIVATE=ROOT/'.dev/private/pg014'
DURATION=65
ADMIN='resource-test-admin-'+'a'*32
UP='resource-test-upstream-'+'b'*32
IMAGE=json.loads((ROOT/'.dev/toolchains.lock.json').read_text())['go']['domestic']

def port():
    with socket.socket() as s:
        s.bind(('127.0.0.1',0));return s.getsockname()[1]
def call(base,path,body=None,key=ADMIN,timeout=30):
    headers={'Authorization':'Bearer '+key}
    if body is not None:headers['Content-Type']='application/json'
    req=urllib.request.Request(base+path,data=None if body is None else json.dumps(body).encode(),headers=headers)
    try:
        with urllib.request.urlopen(req,timeout=timeout) as r:return r.status,r.read()
    except urllib.error.HTTPError as e:return e.code,e.read()
def admin(base,path,body=None):
    status,raw=call(base,'/api/admin/'+path,body)
    if status!=200:raise AssertionError((path,status,raw[:200]))
    return json.loads(raw)['data']
class Provider(http.server.BaseHTTPRequestHandler):
    protocol_version='HTTP/1.1'
    def log_message(self,*_):pass
    def do_POST(self):
        try:
            body=json.loads(self.rfile.read(int(self.headers['Content-Length'])))
            if body.get('bench_fail'):
                raw=b'{"error":{"code":"provider_failed","message":"fixture failure"}}'
                self.send_response(500);self.send_header('Content-Type','application/json');self.send_header('Content-Length',str(len(raw)));self.end_headers();self.wfile.write(raw)
            elif body.get('stream'):
                self.send_response(200);self.send_header('Content-Type','text/event-stream');self.send_header('Connection','close');self.end_headers()
                for _ in range(24):
                    self.wfile.write(b'data: {"choices":[{"delta":{"content":"hello"}}]}\n\n');self.wfile.flush();time.sleep(.5)
                self.wfile.write(b'data: [DONE]\n\n');self.wfile.flush();self.close_connection=True
            else:
                raw=b'{"choices":[{"message":{"content":"hello"}}],"usage":{"prompt_tokens":10,"completion_tokens":2}}'
                self.send_response(200);self.send_header('Content-Type','application/json');self.send_header('Content-Length',str(len(raw)));self.end_headers();self.wfile.write(raw)
        except (BrokenPipeError,ConnectionResetError):pass

def inspect(name):return json.loads(subprocess.check_output(['docker','inspect',name]))[0]
def proc_sample(pid):
    stat=Path(f'/proc/{pid}/stat').read_text().split()
    return {'rss_bytes':int(stat[23])*os.sysconf('SC_PAGE_SIZE'),'cpu_ticks':int(stat[13])+int(stat[14])}
def run_case(folder,seed,budget,mode):
    case=f'{budget}m-{mode}';directory=folder/case;directory.mkdir();shutil.copytree(seed,directory/'data')
    p=port();base=f'http://127.0.0.1:{p}'
    config={'server':{'listen':f'127.0.0.1:{p}'},'storage':{'driver':'sqlite','data_dir':'/bench/data'},'auth':{'admin_key':ADMIN,'upstream_keys':[{'id':'upstream-a','value':UP},{'id':'upstream-b','value':'resource-test-upstream-c-'+'c'*32}]}}
    (directory/'config.json').write_text(json.dumps(config));(directory/'config.json').chmod(0o600)
    name='prismgate-resource-'+case
    subprocess.run(['docker','run','-d','--name',name,'--network=host','--cpus=.75','--memory=160m','--memory-swap=160m','--pids-limit=96','-e','GOMEMLIMIT=96MiB','-e','GOMAXPROCS=1','--mount',f'type=bind,source={directory},target=/bench','--mount',f'type=bind,source={ROOT}/build/dev/prismgate,target=/prismgate,readonly','--entrypoint','/prismgate',IMAGE,'serve','--config','/bench/config.json'],check=True,stdout=subprocess.DEVNULL)
    rows=[];requests=[];errors=[];publications=[];stop=threading.Event();refreshes=[0];state={}
    try:
        for _ in range(100):
            try:
                if call(base,'/healthz')[0]==200:break
            except OSError:pass
            time.sleep(.1)
        else:raise AssertionError('container did not start')
        state=inspect(name);pid=state['State']['Pid'];start=time.monotonic();runtime_start=admin(base,'runtime');opened=None
        if mode=='open':opened=admin(base,'runtime');refreshes[0]+=1
        def sampler():
            while not stop.is_set():
                try:
                    ps=proc_sample(pid);runtime=admin(base,'runtime') # fixed harness observation, identical in every arm
                    tmp=directory/'data'/'tmp';temporary=sum(p.stat().st_size for p in tmp.glob('*') if p.is_file()) if tmp.exists() else 0
                    ops=runtime['operations'];rows.append({'t':round(time.monotonic()-start,3),**ps,'heap_bytes':runtime['heap_alloc_bytes'],'goroutines':runtime['goroutines'],'active':ops['active'],'queued':ops['queued'],'parse_bytes':ops['parse_bytes'],'temporary_budget_bytes':ops['temporary_bytes'],'temporary_disk_bytes':temporary,'snapshot_bytes':ops['snapshot_bytes'],'snapshot_versions':ops['snapshot_versions'],'log_bytes':ops['log_bytes'],'health':ops['log_health']})
                except Exception as e:errors.append('sample: '+type(e).__name__)
                stop.wait(1)
        def refresher():
            while not stop.is_set():
                try:admin(base,'runtime');refreshes[0]+=1
                except Exception as e:errors.append('refresh: '+type(e).__name__)
                stop.wait(.2)
        def publisher():
            for at in [20,40,60]:
                if stop.wait(max(0,start+at-time.monotonic())):return
                try:
                    d=admin(base,'draft');settings=d['config']['settings'];settings['timeouts']['first_response_seconds']=180+(at//20)%2
                    req=urllib.request.Request(base+'/api/admin/draft',data=json.dumps({'draft_revision':d['revision'],'settings':settings}).encode(),headers={'Authorization':'Bearer '+ADMIN,'Content-Type':'application/json'},method='PATCH')
                    with urllib.request.urlopen(req,timeout=30) as response:d=json.loads(response.read())['data']
                    result=admin(base,'draft/publish',{'expected_draft_revision':d['revision'],'expected_active_version':d['base_version_id'],'note':f'resource benchmark {at}'})
                    publications.append({'at':at,'version':result['version_id']})
                except Exception as e:errors.append('publish: '+str(e))
        def inference(index,initial=False):
            begin=time.monotonic();large=(index>=1000);fail=(index%10==9 and not initial and not large);stream=initial or (index%3==0 and not fail and not large)
            body={'model':f'bench-model-{index%200:03d}-{index%10:02d}','messages':[{'role':'user','content':'x'*((8<<20)-512 if large else (4096 if stream else 1<<20))}],'stream':stream,'bench_fail':fail}
            try:
                status,raw=call(base,'/v1/chat/completions',body,UP,timeout=35)
                complete=not stream or b'[DONE]' in raw
                requests.append({'id':index,'initial':initial,'large':large,'expected_failure':fail,'stream':stream,'status':status,'complete':complete,'error_code':(json.loads(raw).get('error',{}).get('code') if status>=400 else None),'ms':round((time.monotonic()-begin)*1000,3)})
            except Exception as e:errors.append('inference: '+type(e).__name__)
        threads=[threading.Thread(target=sampler),threading.Thread(target=publisher)]
        if mode=='refresh':threads.append(threading.Thread(target=refresher))
        for t in threads:t.start()
        with concurrent.futures.ThreadPoolExecutor(max_workers=24) as pool:
            futures=[pool.submit(inference,i,True) for i in range(16)]
            # First prove 16 simultaneous small SSEs; then the mixed phase.
            for future in futures:future.result()
            # Fixed open-loop schedule after the burst: 2.5 requests/s.
            for i in range(16,16+int((DURATION-13)/0.4)):
                at=start+13+(i-16)*.4
                if at>time.monotonic():time.sleep(at-time.monotonic())
                futures.append(pool.submit(inference,i))
            for future in futures:future.result()
            # Large requests run serially after long streams drain: the 32MiB
            # parser budget intentionally does not promise 16 x 8MiB bodies.
            for i in range(1000,1003):inference(i)
        stop.set()
        for t in threads:t.join()
        time.sleep(2);end_runtime=admin(base,'runtime');settled=proc_sample(pid)
        subprocess.run(['docker','stop','-t','135',name],check=True,stdout=subprocess.DEVNULL)
        state=inspect(name)
        lat=sorted(r['ms'] for r in requests if not r['expected_failure']);short=sorted(r['ms'] for r in requests if not r['stream'] and not r['expected_failure'])
        elapsed=rows[-1]['t']-rows[0]['t'];cpu=(rows[-1]['cpu_ticks']-rows[0]['cpu_ticks'])/os.sysconf('SC_CLK_TCK')/elapsed*100
        unexpected=[r for r in requests if r['status']!=(500 if r['expected_failure'] else 200) or not r['complete']]
        summary={'case':case,'host_budget_label_mib':budget,'mode':mode,'duration_s':DURATION,'measurement_s':round(time.monotonic()-start,3),'request_count':len(requests),'failures_expected':sum(r['expected_failure'] for r in requests),'unexpected_requests':len(unexpected),'errors':errors,'cpu_percent_mean':round(cpu,3),'rss_peak_bytes':max(r['rss_bytes'] for r in rows),'rss_settled_bytes':settled['rss_bytes'],'heap_peak_sampled_bytes':max(r['heap_bytes'] for r in rows),'active_peak':max(r['active'] for r in rows),'queue_peak':max(r['queued'] for r in rows),'temporary_peak_bytes':max(r['temporary_disk_bytes'] for r in rows),'p95_ms':lat[math.ceil(len(lat)*.95)-1],'short_p95_ms':short[math.ceil(len(short)*.95)-1],'publications':publications,'additional_refreshes':refreshes[0],'oom_killed':state['State']['OOMKilled'],'exit_code':state['State']['ExitCode'],'end_operations':end_runtime['operations']}
        OUT.mkdir(parents=True,exist_ok=True);(OUT/(case+'.json')).write_text(json.dumps({'summary':summary,'samples':rows,'requests':requests},indent=2))
        print(json.dumps({k:v for k,v in summary.items() if k not in ('end_operations','errors')},ensure_ascii=False),flush=True)
        if end_runtime['operations']['parse_bytes'] or end_runtime['operations']['temporary_bytes'] or end_runtime['operations']['active'] or end_runtime['operations']['queued']:raise AssertionError('inflight budget leak')
        if errors or unexpected or state['State']['OOMKilled'] or state['State']['ExitCode']!=0 or len(publications)!=3:raise AssertionError(case+' failed; inspect raw artifact')
        return summary
    finally:
        stop.set();subprocess.run(['docker','rm','-f',name],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)

def main():
    PRIVATE.mkdir(parents=True,exist_ok=True);OUT.mkdir(parents=True,exist_ok=True)
    # Capture fixed co-resident workload and host resources without credentials.
    before={'binary_sha256':hashlib.sha256((ROOT/'build/dev/prismgate').read_bytes()).hexdigest(),'source_commit':subprocess.check_output(['git','rev-parse','HEAD'],cwd=ROOT).decode().strip(),'meminfo':Path('/proc/meminfo').read_text(),'loadavg':Path('/proc/loadavg').read_text(),'cpu_count':os.cpu_count(),'containers':subprocess.check_output(['docker','ps','--format','{{.Names}} {{.Image}}']).decode(),'experiment':'same real host, application-only cgroup limit; 512/1024 MiB labels reserve 352/864 MiB conceptually, not actual small hosts; no co-tenant cgroup imposed','app_cpu':.75,'app_memory_mib':160,'gomemlimit_mib':96,'gomaxprocs':1,'concurrency':16,'queue':8,'duration_s':DURATION,'refresh_period_s':.2,'observation_period_s':1,'pass_thresholds':{'unexpected_errors':0,'oom':0,'rss_mib':160,'short_p95_ms':1500,'mean_cpu_percent':65,'refresh_short_p95_increase_ms':150,'refresh_cpu_increase_points':8},'fixture':{'channels':200,'models_per_channel':10,'keys_per_channel':4,'large_request_bytes':(8<<20)-512,'small_stream_request_bytes':4096,'normal_request_bytes':1<<20,'stream_duration_s':12,'provider_failure_ratio':.1}}
    (OUT/'environment.json').write_text(json.dumps(before,indent=2))
    server=http.server.ThreadingHTTPServer(('127.0.0.1',0),Provider);threading.Thread(target=server.serve_forever,daemon=True).start()
    results=[]
    try:
        with tempfile.TemporaryDirectory(prefix='resource-',dir=PRIVATE) as tmp:
            folder=Path(tmp);seed=folder/'seed'
            subprocess.run([str(ROOT/'build/dev/resource-fixture'),str(seed),f'http://127.0.0.1:{server.server_port}'],check=True)
            for budget in [512,1024]:
                for mode in ['closed','open','refresh']:results.append(run_case(folder,seed,budget,mode))
        for budget in [512,1024]:
            base=next(r for r in results if r['case']==f'{budget}m-closed');refresh=next(r for r in results if r['case']==f'{budget}m-refresh')
            assert refresh['short_p95_ms']-base['short_p95_ms']<150,'refresh latency exceeds fixed budget'
            assert refresh['cpu_percent_mean']-base['cpu_percent_mean']<8,'refresh CPU exceeds fixed budget'
        assert all(r['short_p95_ms']<1500 and r['cpu_percent_mean']<65 and r['rss_peak_bytes']<160*1048576 for r in results),'resource budget exceeded'
        (OUT/'summary.json').write_text(json.dumps(results,indent=2));print('PASS: six limited-container arms; not a shared low-RAM VPS capacity guarantee',flush=True)
    finally:server.shutdown()
if __name__=='__main__':main()
