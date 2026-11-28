#!/usr/bin/env python3
"""FO-003: isolated real PostgreSQL, two OS processes, counted mock HTTP.
No adjacent service credentials/data, no paid traffic, no cross-VPS claim.
"""
import concurrent.futures
import http.server
import importlib.util
import json
import secrets
import subprocess
import tempfile
import threading
import time
import urllib.parse
from pathlib import Path

spec=importlib.util.spec_from_file_location('cluster_helpers',Path(__file__).with_name('cluster-smoke.py'))
m=importlib.util.module_from_spec(spec);spec.loader.exec_module(m)
class Provider(http.server.BaseHTTPRequestHandler):
    calls=[];lock=threading.Lock();entered=threading.Event();release=threading.Event();mode='hold';ids={}
    def log_message(self,*_):pass
    def do_POST(self):
        body=json.loads(self.rfile.read(int(self.headers.get('Content-Length',0))))
        key=self.headers.get('Authorization');ip=self.headers.get('X-Real-IP')
        with self.lock:self.calls.append({'key':key,'ip':ip,'previous':body.get('previous_response_id'),'path':self.path})
        if key.startswith('Bearer A') and self.mode in ('hold','quota'):
            if self.mode=='hold':self.entered.set();self.release.wait(10)
            self.send_response(403);self.send_header('Content-Type','application/json');self.end_headers();self.wfile.write(b'{"error":{"code":"insufficient_user_quota","message":"wallet quota insufficient"}}');return
        self.send_response(200);self.send_header('Content-Type','application/json');self.end_headers()
        if self.path=='/v1/responses':
            identity=secrets.token_hex(8);self.ids[identity]=(key,ip)
            self.wfile.write(json.dumps({'id':identity,'output':[]}).encode())
        else:self.wfile.write(b'{"choices":[{"message":{"content":"ok"}}]}')
def main():
    database='prismgate_fo_'+secrets.token_hex(8);m.sql('prismgate','CREATE DATABASE '+database)
    provider=http.server.ThreadingHTTPServer(('127.0.0.1',0),Provider);threading.Thread(target=provider.serve_forever,daemon=True).start()
    children=[];checks=[]
    try:
      with tempfile.TemporaryDirectory(prefix='fo003-',dir=m.ROOT/'.dev/private') as folder:
        folder=Path(folder);seed=urllib.parse.urlsplit(m.SEED.read_text().strip());dsn=urllib.parse.urlunsplit(seed._replace(path='/'+database));master=secrets.token_bytes(32);addresses=[]
        for name in ['node-a','node-b']:
            directory=folder/name;directory.mkdir();(directory/'master.key').write_bytes(master);(directory/'master.key').chmod(0o600);(directory/'dsn').write_text(dsn);(directory/'dsn').chmod(0o600)
            address=f'127.0.0.1:{m.port()}';addresses.append('http://'+address)
            config={'server':{'listen':address},'storage':{'driver':'postgres','data_dir':str(directory),'dsn_file':str(directory/'dsn')},'auth':{'admin_key':m.ADMIN,'upstream_keys':[{'id':'upstream-a','value':m.UP_A},{'id':'upstream-b','value':m.UP_B}]},'cluster':{'id':'fo003','instance_id':name,'auth_epoch':1}}
            path=directory/'config.json';path.write_text(json.dumps(config));path.chmod(0o600)
            with (folder/(name+'.log')).open('wb') as log:children.append(subprocess.Popen([str(m.BINARY),'serve','--config',str(path)],stdout=log,stderr=log))
        a,b=addresses
        def api(address,path,data=None,method=None,want=200):
            code,raw,_=m.call(address,'/api/admin/'+path,data,method=method);m.require(code==want,f'{path}: unexpected status {code}');return json.loads(raw).get('data')
        def ready(address):
            for _ in range(120):
                try:
                    if m.call(address,'/readyz',key=None)[0]==200:return
                except OSError:pass
                time.sleep(.05)
            raise AssertionError('node readiness')
        ready(a);ready(b)
        d=api(a,'draft');settings=d['config']['settings'];settings['timeouts']['total_seconds']=1;d=api(a,'draft',{'draft_revision':d['revision'],'settings':settings},method='PATCH')
        ids=[];keys=[];inputs=[]
        for i,label in enumerate(['A','B']):
            ch={'name':label,'adapter':'newapi','base_url':f'http://127.0.0.1:{provider.server_port}','enabled':True,'protocols':['openai_chat','openai_responses'],'timeouts':{'total_seconds':1},'error_rules':[],'ip_rewrite':{'enabled':True,'headers':['X-Real-IP'],'addresses':[f'192.0.{2+i}.{j}' for j in range(1,5)]}}
            inputs.append(ch);d=api(a,'channels',{'draft_revision':d['revision'],**ch});cid=d['config']['channels'][-1]['id'];ids.append(cid)
            imported=api(b,'keys/import',{'draft_revision':d['revision'],'channel_id':cid,'format':'lines','content':'A1\nA2\nA3' if i==0 else 'B1'});keys.extend(item['key_id'] for item in imported['items']);d=api(a,'draft')
        policy={'mode':'failover','max_channels':{'mode':'limited','max':3},'max_keys_per_channel':{'mode':'limited','max':1},'max_calls':{'mode':'limited','max':6},'total_seconds':4,'triggers':{'quota':True,'rate_limit':True,'temporary_unavailable':True,'model_unavailable':True,'connect_before_send':True,'ambiguous_transport':False}}
        d=api(a,'models',{'draft_revision':d['revision'],'public_name':'joint-model','protocols':['openai_chat','openai_responses'],'channel_strategy':'round_robin','routing_policy':policy,'channel_bindings':[{'association_id':'','channel_id':cid,'enabled':True,'weight':1,'routing_strategy':'round_robin','routes':[{'target_route_id':'','downstream_name':'target-'+str(i),'enabled':True,'weight':1}]} for i,cid in enumerate(ids)],'price':{'billing_type':'token','input_usd_per_million':'1','output_usd_per_million':'2','cache_read_usd_per_million':'0','cache_write_usd_per_million':'0'}})
        old=api(a,'draft/publish',{'expected_draft_revision':d['revision'],'expected_active_version':1})['version_id']
        def invoke(address,body):return m.call(address,'/v1/chat/completions',body,m.UP_A,timeout=8)
        with concurrent.futures.ThreadPoolExecutor(max_workers=1) as pool:
            start=time.monotonic();future=pool.submit(invoke,a,{'model':'joint-model'});m.require(Provider.entered.wait(4),'inflight did not enter')
            state=next(k for k in api(b,'keys')['items'] if k['id']==keys[0]);api(b,'keys/state',{'enabled':False,'items':[{'key_id':keys[0],'expected_revision':state['state_revision']}]});state=next(k for k in api(b,'keys')['items'] if k['id']==keys[0]);api(b,'keys/state',{'enabled':True,'items':[{'key_id':keys[0],'expected_revision':state['state_revision']}]})
            d=api(b,'draft');model=d['config']['models'][0];model={k:v for k,v in model.items() if k!='id'};model['routing_policy']['total_seconds']=1;model['routing_policy']['max_calls']['max']=1
            d=api(b,'models/'+d['config']['models'][0]['id'],{'draft_revision':d['revision'],**model},method='PATCH')
            channel=dict(inputs[0]);channel['ip_rewrite']={**channel['ip_rewrite'],'rebind_keys':[keys[0]]};d=api(b,'channels/'+ids[0],{'draft_revision':d['revision'],**channel},method='PATCH')
            new=api(b,'draft/publish',{'expected_draft_revision':d['revision'],'expected_active_version':old})['version_id']
            lifetime=next(v for v in api(b,'resources/lifetimes') if v['version_id']==old)
            m.require(lifetime['max_seconds']==4 and not lifetime['resources_released'],'model lifetime lost')
            d=api(b,'draft');api(b,'resources/collect',{'draft_revision':d['revision']});reservations=api(b,'keys/'+keys[0]+'/reservations');m.require(any(x['address']=='192.0.2.1' for x in reservations),'old IP prematurely released')
            # Real elapsed time exceeds both old global/channel 1-second totals.
            while time.monotonic()-start<1.2:time.sleep(.02)
            Provider.release.set();m.require(future.result(timeout=5)[0]==200,'inflight budget changed by publication')
        state=next(k for k in api(b,'keys')['items'] if k['id']==keys[0]);m.require(state['enabled'],'late quota overwrote remote restore');checks.append('inflight-model-total-and-budget-pinned-across-shorter-publication-late-CAS-and-IP-retention')
        Provider.mode='quota';before=len(Provider.calls);code,body,_=invoke(b,{'model':'joint-model'});m.require(code==503 and b'model_unavailable' in body and len(Provider.calls)==before+1,'node B ignored published one-call budget');checks.append('new-request-shared-budget-model-level-exhaustion')
        # Business rollback restores policy and bindings, never runtime Key state.
        d=api(a,'draft');api(a,'releases/rollback',{'expected_draft_revision':d['revision'],'expected_active_version':new,'source_version':old});state=next(k for k in api(b,'keys')['items'] if k['id']==keys[0]);m.require(not state['enabled'],'rollback re-enabled quota Key');checks.append('business-rollback-keeps-disabled-Key')
        # Independent OS processes must authorize against shared latest Key state.
        before=len(Provider.calls)
        for address in [a,b]:
            code,_,_=invoke(address,{'model':'joint-model'})
            m.require(code==200,'shared-disable failover did not succeed')
        m.require(all(call['key']!='Bearer A1' for call in Provider.calls[before:]),'another process reused disabled A1')
        checks.append('cross-process-latest-disabled-Key-excluded-from-new-authorization')
        Provider.mode='normal'
        def response(address,body):return m.call(address,'/v1/responses',body,m.UP_A)
        code,raw,_=response(a,{'model':'joint-model','input':'hello'});m.require(code==200,'create response');rid=json.loads(raw)['id'];before=len(Provider.calls)
        code,raw,_=response(b,{'model':'joint-model','input':'next','previous_response_id':rid});m.require(code==200 and len(Provider.calls)==before+1,'continuation count');continued=json.loads(raw)['id'];m.require(Provider.ids[rid]==Provider.ids[continued],'cross-node identity/IP changed');checks.append('cross-process-Responses-original-channel-target-Key-and-IP')
        # Drop only this isolated database's serving pools through a temporary CONNECT denial.
        m.sql('prismgate',f'ALTER DATABASE {database} WITH ALLOW_CONNECTIONS false');m.sql('prismgate',f"SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname='{database}' AND pid<>pg_backend_pid()")
        before=len(Provider.calls)
        for address in [a,b]:m.require(invoke(address,{'model':'joint-model'})[0]==503,'outage failed open')
        m.require(len(Provider.calls)==before,'outage dispatched provider');checks.append('real-PG-outage-both-processes-no-new-provider-call')
        m.sql('prismgate',f'ALTER DATABASE {database} WITH ALLOW_CONNECTIONS true')
        output=m.ROOT/'.dev/private/fo003';output.mkdir(exist_ok=True);(output/'cluster.json').write_text(json.dumps({'result':'passed','kind':'same-host-two-OS-processes-isolated-real-PG-counted-mock-HTTP','checks':checks},indent=2)+'\n');print('FO-003 cluster passed: '+', '.join(checks))
    finally:
        Provider.release.set()
        for child in children:
            if child.poll() is None:child.terminate()
        for child in children:
            try:child.wait(timeout=8)
            except subprocess.TimeoutExpired:child.kill();child.wait()
        provider.shutdown();provider.server_close();m.sql('prismgate',f'DROP DATABASE {database} WITH (FORCE)')
if __name__=='__main__':main()
