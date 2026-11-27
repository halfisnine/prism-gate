#!/usr/bin/env python3
"""Real candidate Compose, non-root readonly runtime, Nginx sockets and drain.
Project-owned temporary data and local mock provider only. No paid services.
"""
import concurrent.futures
import http.server
import http.client
import ssl
import json
import os
from pathlib import Path
import re
import socket
import subprocess
import tempfile
import threading
import time
import urllib.error
import urllib.request

ROOT=Path(__file__).resolve().parents[1]
IMAGE=os.environ.get('PRISMGATE_TEST_IMAGE','prismgate:pg015-candidate')
NGINX=os.environ.get('PRISMGATE_TEST_NGINX_IMAGE','mirror.ccs.tencentyun.com/library/nginx@sha256:552e7481ca93ffccd046aa658dbbed22caefbc09c66fa7cd247cbb90b8a5c609')

def run(args,**kw):return subprocess.run(args,check=True,stdout=subprocess.PIPE,stderr=subprocess.PIPE,**kw)
def port():
 with socket.socket() as s:s.bind(('127.0.0.1',0));return s.getsockname()[1]
def call(base,path,body=None,key=None,timeout=10):
 headers={'Authorization':'Bearer '+key} if key else {}
 if body is not None:headers['Content-Type']='application/json'
 req=urllib.request.Request(base+path,data=None if body is None else json.dumps(body).encode(),headers=headers)
 try:
  with urllib.request.urlopen(req,timeout=timeout) as r:return r.status,r.read()
 except urllib.error.HTTPError as e:return e.code,e.read()
def api(base,key,path,body=None):
 status,raw=call(base,'/api/admin/'+path,body,key)
 assert status==200,(path,status,raw[:200]);return json.loads(raw)['data']
class Provider(http.server.BaseHTTPRequestHandler):
 calls=[];lock=threading.Lock();entered=threading.Event();mode='normal'
 def log_message(self,*_):pass
 def do_POST(self):
  try:self.post()
  except (BrokenPipeError,ConnectionResetError):pass
 def post(self):
  raw=self.rfile.read(int(self.headers.get('Content-Length',0)))
  with self.lock:self.calls.append(raw)
  if self.mode=='drop':self.connection.shutdown(socket.SHUT_RDWR);self.connection.close();return
  body=json.loads(raw)
  if body.get('stream'):
   self.send_response(200);self.send_header('Content-Type','text/event-stream');self.end_headers()
   self.wfile.write(b'data: {"choices":[{"delta":{"content":"start"}}]}\n\n');self.wfile.flush();self.entered.set()
   for _ in range(12):time.sleep(.1);self.wfile.write(b': heartbeat\n\n');self.wfile.flush()
   self.wfile.write(b'data: [DONE]\n\n');self.wfile.flush()
  else:
   self.send_response(200);self.send_header('Content-Type','application/json');self.end_headers();self.wfile.write(b'{"choices":[{"message":{"content":"container-ok"}}]}')

def main():
 private=ROOT/'.dev/private';private.mkdir(exist_ok=True)
 bridge=run(['docker','network','inspect','bridge','--format','{{(index .IPAM.Config 0).Gateway}}']).stdout.decode().strip()
 provider=http.server.ThreadingHTTPServer((bridge,0),Provider);threading.Thread(target=provider.serve_forever,daemon=True).start()
 result={'kind':'local real Compose/Nginx + mock provider; not a real client or cross-VPS test','image':IMAGE,'checks':[]}
 with tempfile.TemporaryDirectory(prefix='deployment-',dir=private) as tmp:
  directory=Path(tmp);config_dir=directory/'config';data=directory/'data';config_dir.mkdir();data.mkdir();(config_dir/'data').mkdir()
  uid,gid=(10001,10001) if os.geteuid()==0 else (os.getuid(),os.getgid())
  for p in [config_dir,data,config_dir/'data']:
   p.chmod(0o700)
   if os.geteuid()==0:os.chown(p,uid,gid)
  run(['docker','run','--rm','--user',f'{uid}:{gid}','-v',f'{config_dir}:/config',IMAGE,'init-config','--config','/config/config.yaml'])
  config=config_dir/'config.yaml';raw=config.read_text();admin=re.search(r'^\s*admin_key:\s*(\S+)',raw,re.M)[1];keys=re.findall(r'^\s*value:\s*(\S+)',raw,re.M)
  assert len(set(keys+[admin]))==3 and config.stat().st_mode&0o777==0o600
  startup={'server':{'listen':':8080'},'auth':{'admin_key':admin,'upstream_keys':[{'id':'upstream-a','value':keys[0]},{'id':'upstream-b','value':keys[1]}]},'storage':{'driver':'sqlite','data_dir':'data'},'shutdown':{'drain_timeout':'3s','log_flush_timeout':'1s'}}
  config.write_text(json.dumps(startup));config.chmod(0o600)
  listen=port();base=f'http://127.0.0.1:{listen}';env={**os.environ,'PRISMGATE_IMAGE':IMAGE,'PRISMGATE_CONFIG_DIR':str(config_dir),'PRISMGATE_DATA_DIR':str(data),'PRISMGATE_BIND':'127.0.0.1','PRISMGATE_PORT':str(listen),'PRISMGATE_UID':str(uid),'PRISMGATE_GID':str(gid)}
  compose=['docker','compose','--project-name','prismgate-pg015-test','-f',str(ROOT/'compose.yaml')]
  try:
   run(compose+['up','-d','--no-build'],env=env)
   for _ in range(100):
    try:
     if call(base,'/healthz')[0]==200:break
    except OSError:pass
    time.sleep(.1)
   else:raise AssertionError('container not live')
   cid=run(compose+['ps','-q','prismgate'],env=env).stdout.decode().strip();inspection=json.loads(run(['docker','inspect',cid]).stdout)[0]
   assert inspection['HostConfig']['ReadonlyRootfs'] and inspection['Config']['User']==f'{uid}:{gid}' and uid!=0
   assert inspection['HostConfig']['Memory']==160*1048576 and inspection['HostConfig']['NanoCpus']==750000000
   run(['docker','exec',cid,'/app/prismgate','healthcheck','--config','/config/config.yaml'])
   assert b'<html' in call(base,'/admin/')[1];result['checks'].append('real-compose-nonroot-readonly-resource-limits-embedded-web-healthsocket')
   d=api(base,admin,'draft');d=api(base,admin,'channels',{'draft_revision':d['revision'],'name':'deployment-fixture','adapter':'newapi','base_url':f'http://{bridge}:{provider.server_port}','enabled':True,'protocols':['openai_chat'],'timeouts':{},'error_rules':[]});ch=d['config']['channels'][0]['id']
   api(base,admin,'keys/import',{'draft_revision':d['revision'],'channel_id':ch,'format':'single','content':'deployment-fixture-provider-key'})
   d=api(base,admin,'draft');d=api(base,admin,'models',{'draft_revision':d['revision'],'public_name':'deployment-public','channel_id':ch,'protocols':['openai_chat'],'routing_strategy':'round_robin','routes':[{'target_route_id':'','downstream_name':'native','enabled':True,'weight':1}],'price':{'billing_type':'token','input_usd_per_million':'1','output_usd_per_million':'2','cache_read_usd_per_million':'0','cache_write_usd_per_million':'0','usd_per_request':None,'free_confirmed':False}})
   published=api(base,admin,'draft/publish',{'expected_draft_revision':d['revision'],'expected_active_version':1})['version_id']
   assert call(base,'/v1/chat/completions',{'model':'deployment-public'},keys[0])[0]==200
   master=(data/'master.key').read_bytes();run(compose+['restart'],env=env)
   for _ in range(100):
    try:
     if call(base,'/readyz')[0]==200:break
    except OSError:pass
    time.sleep(.1)
   assert (data/'master.key').read_bytes()==master and api(base,admin,'draft')['base_version_id']==published
   result['checks'].append('persistent-config-master-secret-after-compose-restart')
   tls_cert=directory/'provider.crt';tls_key=directory/'provider.key'
   run(['openssl','req','-x509','-newkey','rsa:2048','-nodes','-keyout',str(tls_key),'-out',str(tls_cert),'-days','1','-subj','/CN=fixture','-addext',f'subjectAltName=IP:{bridge}'])
   tls_provider=http.server.ThreadingHTTPServer((bridge,0),Provider);tls_context=ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER);tls_context.load_cert_chain(tls_cert,tls_key);tls_provider.socket=tls_context.wrap_socket(tls_provider.socket,server_side=True);threading.Thread(target=tls_provider.serve_forever,daemon=True).start()
   try:
    for target,expected in [(f'https://{bridge}:{tls_provider.server_port}',502),(f'http://{bridge}:{provider.server_port}',200)]:
     d=api(base,admin,'draft');body={'draft_revision':d['revision'],'name':'deployment-fixture','adapter':'newapi','base_url':target,'enabled':True,'protocols':['openai_chat'],'timeouts':{},'error_rules':[]}
     req_edit=urllib.request.Request(base+'/api/admin/channels/'+ch,data=json.dumps(body).encode(),headers={'Authorization':'Bearer '+admin,'Content-Type':'application/json'},method='PATCH')
     with urllib.request.urlopen(req_edit) as response:d=json.loads(response.read())['data']
     api(base,admin,'draft/publish',{'expected_draft_revision':d['revision'],'expected_active_version':d['base_version_id']})
     before=len(Provider.calls);status,_=call(base,'/v1/chat/completions',{'model':'deployment-public'},keys[0]);assert status==expected,(target,status)
     if expected==502:assert len(Provider.calls)==before
    result['checks'].append('http-entrypoint-https-downstream-rejects-untrusted-certificate')
   finally:tls_provider.shutdown()

   # One committed stream drains after SIGTERM; no new request reaches provider.
   Provider.entered.clear()
   req=urllib.request.Request(base+'/v1/chat/completions',data=b'{"model":"deployment-public","stream":true}',headers={'Authorization':'Bearer '+keys[0],'Content-Type':'application/json'})
   with urllib.request.urlopen(req,timeout=8) as stream:
    assert b'data:' in stream.readline() and Provider.entered.wait(2)
    before=len(Provider.calls);started=time.monotonic();run(['docker','kill','--signal=TERM',cid]);time.sleep(.15)
    try:assert call(base,'/readyz',timeout=1)[0]!=200
    except OSError:pass
    remaining=stream.read();assert b'[DONE]' in remaining and time.monotonic()-started>=.8
    assert len(Provider.calls)==before
   code=run(['docker','wait',cid]).stdout.decode().strip();assert code=='0',code
   result['checks'].append('sigterm-not-ready-no-new-send-committed-sse-drains-and-clean-exit')
   # Force deadline before the mock's stream ends; termination must remain bounded.
   startup['shutdown']['drain_timeout']='200ms';config.write_text(json.dumps(startup));run(compose+['up','-d','--no-build'],env=env)
   for _ in range(100):
    try:
     if call(base,'/readyz')[0]==200:break
    except OSError:pass
    time.sleep(.1)
   cid=run(compose+['ps','-q','prismgate'],env=env).stdout.decode().strip()
   with urllib.request.urlopen(req,timeout=8) as stream:
    assert b'data:' in stream.readline();started=time.monotonic();run(['docker','kill','--signal=TERM',cid])
    try:
     remaining=stream.read();assert b"[DONE]" not in remaining
    except http.client.IncompleteRead as e:assert b"[DONE]" not in e.partial
    except OSError:pass
   run(['docker','wait',cid]);assert time.monotonic()-started<4
   result['checks'].append('forced-drain-deadline-bounds-stream-and-log-flush')
  finally:run(compose+['down','--remove-orphans'],env=env)
  # A real Nginx with two mock gateways. Either can execute and then drop.
  provider_b=http.server.ThreadingHTTPServer((bridge,0),Provider);threading.Thread(target=provider_b.serve_forever,daemon=True).start()
  proxy=port();nginx_conf=directory/'nginx.conf';snippet=(ROOT/'deploy/nginx/prismgate.conf').read_text().replace('127.0.0.1:8081',f'{bridge}:{provider.server_port}').replace('127.0.0.1:8082',f'{bridge}:{provider_b.server_port}').replace('listen 8080;',f'listen {proxy};')
  nginx_conf.write_text('events {}\nhttp { access_log off; '+snippet+' }');nginx_conf.chmod(0o644)
  name='prismgate-pg015-nginx'
  try:
   run(['docker','run','-d','--name',name,'-p',f'127.0.0.1:{proxy}:{proxy}','-v',f'{nginx_conf}:/etc/nginx/nginx.conf:ro',NGINX]);time.sleep(.4)
   Provider.mode='drop';before=len(Provider.calls);status,_=call(f'http://127.0.0.1:{proxy}','/v1/chat/completions',{'model':'native'},timeout=4)
   assert status==502 and len(Provider.calls)==before+1,'Nginx replayed a POST'
   Provider.mode='normal';started=time.monotonic();req2=urllib.request.Request(f'http://127.0.0.1:{proxy}/v1/chat/completions',data=b'{"model":"native","stream":true}',headers={'Content-Type':'application/json'})
   with urllib.request.urlopen(req2,timeout=4) as r:assert b'data:' in r.readline() and time.monotonic()-started<.8 and b'[DONE]' in r.read()
   result['checks'].append('real-nginx-post-executed-disconnect-once-and-sse-first-event-unbuffered')
  finally:
   subprocess.run(['docker','rm','-f',name],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
   provider_b.shutdown()
 provider.shutdown()
 result['image_id']=json.loads(run(['docker','image','inspect',IMAGE]).stdout)[0]['Id'];result['result']='PASS'
 output=ROOT/'docs/evidence/artifacts/pg015';output.mkdir(parents=True,exist_ok=True);(output/'deployment-smoke.json').write_text(json.dumps(result,indent=2))
 print('Deployment smoke passed: '+', '.join(result['checks']))
if __name__=='__main__':main()
