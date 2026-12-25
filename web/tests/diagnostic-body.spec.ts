import {test,expect} from './isolated-service';
import {createServer} from 'node:http';
import {readFile} from 'node:fs/promises';
const admin='foundation-test-admin-'+'a'.repeat(32),upstream='foundation-test-upstream-a-'+'b'.repeat(32),headers={Authorization:`Bearer ${admin}`};

test('异常正文真实采集、头尾预览、全文搜索定位下载，超限片段及二进制只读查看',async({page,request},info)=>{
 test.setTimeout(90000);
 const raw=Buffer.from(JSON.stringify({error:{code:'custom_error',message:'HEAD-BEGIN-'+ '甲'.repeat(35000)+'MIDDLE-NEEDLE-中文'+'乙'.repeat(35000)+'TAIL-END'},model:'native-diagnostic',html:'<img src=x onerror="window.__bodyExecuted=true">'}));
 const binary=Buffer.from([0xff,0,0xf0,0x28,0x8c,0x28]);let reply=raw,calls=0;
 const server=createServer((req,res)=>{req.resume();req.on('end',()=>{calls++;res.statusCode=500;res.end(reply);});});await new Promise<void>(r=>server.listen(0,'127.0.0.1',r));const address=server.address();if(!address||typeof address==='string')throw Error('provider');
 try{
 const read=async(path:string)=>(await(await request.get('/api/admin/live/'+path,{headers})).json()).data;
 const write=async(path:string,data:unknown)=>{const r=await request.post('/api/admin/live/'+path,{headers,data});expect(r.status(),await r.text()).toBe(200);return(await r.json()).data;};
 let d=await read('draft');d=await write('channels',{draft_revision:d.revision,name:'诊断浏览器渠道',adapter:'newapi',base_url:`http://127.0.0.1:${address.port}`,enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});const ch=d.config.channels.at(-1).id;
 await write('keys/import',{draft_revision:d.revision,channel_id:ch,format:'single',content:'local-diagnostic-test'});d=await read('draft');await write('models',{draft_revision:d.revision,public_name:'diagnostic-public',channel_id:ch,protocols:['openai_chat'],routing_strategy:'round_robin',routes:[{downstream_name:'native-diagnostic',enabled:true,weight:1}]});
 const invoke=async()=>{await request.post('/v1/chat/completions',{headers:{Authorization:`Bearer ${upstream}`},data:{model:'diagnostic-public',messages:[{role:'user',content:'original request text'}]}});await expect.poll(async()=>{const logs=await read('logs?limit=50');return logs.items?.length??0;}).toBe(calls);return(await read('logs?limit=50')).items[0].id as string;};
 const id=await invoke();reply=Buffer.from('oversized-'+ 'x'.repeat(9*1024*1024));const oversizedID=await invoke();reply=binary;const binaryID=await invoke();const before=await read('draft'),beforeCalls=calls;
 await page.goto('/admin/#logs');await page.getByLabel('管理员 Key',{exact:true}).fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();
 const writes:string[]=[],bodyRequests:string[]=[];page.on('request',r=>{if(r.url().includes('/api/admin/')&&!['GET','HEAD'].includes(r.method()))writes.push(r.method());if(r.url().includes('/body?'))bodyRequests.push(r.url());});
 await page.addInitScript(()=>{});
 await page.evaluate(()=>{Object.defineProperty(navigator,'clipboard',{configurable:true,value:{writeText:async(text:string)=>{(window as any).__copiedDiagnostic=text;}}});});
 async function open(id:string){
  await page.getByLabel('日志请求 ID',{exact:true}).fill(id);await page.getByRole('button',{name:'筛选',exact:true}).click();
  await page.locator('.request-table tbody tr').first().getByRole('button',{name:'详情',exact:true}).click();
  const detail=page.getByRole('dialog',{name:'请求详情',exact:true});await detail.locator('.persistent-diagnostics > summary').click();await expect(detail.getByRole('button',{name:/供应商返回的响应/})).toBeVisible();return detail;
 }
 let detail=await open(id);expect(bodyRequests).toEqual([]);await detail.getByRole('button',{name:'查看正文 · 供应商返回的响应',exact:true}).click();let viewer=page.getByRole('dialog',{name:'供应商返回的响应',exact:true});
 await expect(viewer.getByLabel('正文片段 1',{exact:true})).toContainText('HEAD-BEGIN');await expect(viewer.getByLabel('正文片段 2',{exact:true})).toContainText('TAIL-END');expect(bodyRequests).toEqual([]);
 await expect(viewer).toContainText('中间省略');await viewer.getByLabel('正文搜索文本',{exact:true}).fill('MIDDLE-NEEDLE');await viewer.getByRole('button',{name:'下一个命中',exact:true}).click();await expect(viewer.getByRole('status')).toContainText('当前片段未找到');
 await page.route('**/api/admin/diagnostics/**/body?*',route=>route.fulfill({status:410,contentType:'application/json',body:'{}'}),{times:1});await viewer.getByRole('button',{name:'加载全文并搜索',exact:true}).click();await expect(viewer.getByRole('alert')).toContainText('超过当前设置的保留期');
 await viewer.getByRole('button',{name:'加载全文并搜索',exact:true}).click();await expect(viewer).toContainText('已载入全文');await viewer.getByRole('button',{name:'下一个命中',exact:true}).click();await expect(viewer.getByLabel('正文片段 1',{exact:true})).toContainText('MIDDLE-NEEDLE-中文');await expect(viewer.getByRole('status')).toContainText(`位置 ${raw.indexOf('MIDDLE-NEEDLE')}`);
 await viewer.getByRole('button',{name:'跳到末尾',exact:true}).click();await expect(viewer.getByLabel('正文片段 1',{exact:true})).toContainText('TAIL-END');await expect(viewer.locator('pre img')).toHaveCount(0);expect(await page.evaluate(()=>(window as any).__bodyExecuted)).toBeUndefined();
 await viewer.getByLabel('原始字节位置',{exact:true}).fill(String(raw.indexOf('MIDDLE-NEEDLE')));await viewer.getByRole('button',{name:'查看指定位置',exact:true}).click();await expect(viewer.getByLabel('正文片段 1',{exact:true})).toContainText('MIDDLE-NEEDLE');
 await viewer.getByRole('button',{name:'复制全文',exact:true}).click();expect(await page.evaluate(()=>(window as any).__copiedDiagnostic)).toBe(raw.toString());
 const downloaded=page.waitForEvent('download');await viewer.getByRole('button',{name:'下载原文',exact:true}).click();const download=await downloaded;expect(await readFile((await download.path())!)).toEqual(raw);
 for(const width of [1440,390]){await page.setViewportSize({width,height:1000});expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);await page.screenshot({path:info.outputPath(`diagnostic-body-${width}.png`),fullPage:true});}
 await page.setViewportSize({width:1440,height:1000});await viewer.getByRole('button',{name:'关闭正文',exact:true}).click();await expect(detail).toBeVisible();await detail.getByRole('button',{name:'收起详情（ESC）',exact:true}).click();
 detail=await open(oversizedID);await detail.getByRole('button',{name:'查看片段 · 供应商返回的响应',exact:true}).click();viewer=page.getByRole('dialog',{name:'供应商返回的响应',exact:true});await expect(viewer).toContainText('仅片段可用');await expect(viewer.getByRole('button',{name:'下载原文',exact:true})).toHaveCount(0);await viewer.getByRole('button',{name:'关闭正文',exact:true}).click();await detail.getByRole('button',{name:'收起详情（ESC）',exact:true}).click();
 detail=await open(binaryID);await detail.getByRole('button',{name:'查看正文 · 供应商返回的响应',exact:true}).click();viewer=page.getByRole('dialog',{name:'供应商返回的响应',exact:true});await expect(viewer).toContainText('二进制或无效 UTF-8');const binaryDownload=page.waitForEvent('download');await viewer.getByRole('button',{name:'下载原文',exact:true}).click();expect(await readFile((await(await binaryDownload).path())!)).toEqual(binary);
 expect(await read('draft')).toEqual(before);expect(calls).toBe(beforeCalls);expect(writes).toEqual([]);
 }finally{server.closeAllConnections();await new Promise<void>(r=>server.close(()=>r()));}
});
