import {saveModelMapping,closeModelEditor} from "./model-editor-helpers";
import {test, expect, type APIRequestContext, type Page} from './isolated-service';
import {createServer} from 'node:http';
const admin = 'foundation-test-admin-'+'a'.repeat(32), headers={Authorization:`Bearer ${admin}`};
async function live(request:APIRequestContext) {return (await(await request.get('/api/admin/live/draft',{headers})).json()).data;}
async function write(request:APIRequestContext,path:string,data:unknown,method='POST') {const r=await request.fetch('/api/admin/live/'+path,{headers,method,data});expect(r.status(),await r.text()).toBe(200);return (await r.json()).data;}
async function login(page:Page, section='models') {await page.goto('/admin/#'+section);await page.getByLabel('管理员 Key',{exact:true}).fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();}
async function addChannel(request:APIRequestContext,name:string,url:string, withKey=true) {let d=await live(request);d=await write(request,'channels',{draft_revision:d.revision,name,base_url:url,adapter:'newapi',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});const ch=d.config.channels.at(-1);if(withKey)await write(request,'keys/import',{draft_revision:d.revision,channel_id:ch.id,format:'single',content:'local-discovery-'+name});return ch;}

test('模型候选：全量搜索滚动、慢请求共享、会话缓存、过期失败保留、设置与保存', async({page,request},info)=>{
 test.setTimeout(90000);
 let calls=0, fail=false, empty=false, release: (()=>void)|undefined, hold=true;
 const provider=createServer(async(req,res)=>{calls++;if(hold)await new Promise<void>(r=>release=r);res.setHeader('content-type','application/json');if(fail){res.writeHead(503);res.end('{}');}else res.end(JSON.stringify({data:empty?[]:Array.from({length:2100},(_,i)=>({id:'model-'+String(i).padStart(4,'0')}))}));});
 await new Promise<void>(r=>provider.listen(0,'127.0.0.1',r));const a=provider.address();if(!a||typeof a==='string')throw Error('listen');
 const errors:string[]=[];page.on('pageerror',e=>errors.push(e.message));
 try {
  const ch=await addChannel(request,'picker-large',`http://127.0.0.1:${a.port}`);
  await login(page);
  const fresh=async()=>{await page.getByRole('button',{name:'新增模型',exact:true}).click();const e=page.getByRole('dialog',{name:'新增模型映射',exact:true});await expect(e).toBeVisible();await e.getByLabel('绑定渠道1',{exact:true}).selectOption(ch.id);return e;};
  let editor=await fresh();await editor.getByLabel('对外模型名称',{exact:true}).fill('picker-public');
  const field=(i=1)=>editor.getByLabel(`渠道1目标模型${i}`,{exact:true});
  await editor.getByRole('button',{name:'添加目标模型',exact:true}).click();
  const before=await live(request);
  await field().click();await expect.poll(()=>calls).toBe(1);
  await field().press("Escape");await field(2).click();await expect(page.locator('.model-target-panel')).toHaveCount(1);expect(calls).toBe(1);
  hold=false;release?.();
  const panel=page.locator('.model-target-panel');
  await expect(panel).toContainText('共2000个');await expect(panel).toContainText('清单可能不完整');
  expect(await panel.getByRole('option').count()).toBeLessThanOrEqual(30);
  await panel.getByRole('listbox').evaluate(e=>e.scrollTop=e.scrollHeight);
  await panel.getByRole('option',{name:'model-1999',exact:true}).click();await expect(field(2)).toHaveValue('model-1999');
  await field().fill('model-001');await expect(panel.getByRole('option')).toHaveCount(10);expect(calls).toBe(1);
  await field().press('ArrowDown');await field().press('Enter');await expect(field()).toHaveValue('model-0010');
  await field().fill('custom-model');await panel.getByRole('button',{name:'使用手动输入：custom-model',exact:true}).click();await expect(field()).toHaveValue('custom-model');
  await field().click();await field().press('Escape');await expect(panel).toHaveCount(0);await expect(editor).toBeVisible();
  await editor.getByRole('button',{name:'批量发现添加',exact:true}).click();
  const batch=page.getByRole('dialog',{name:'下游模型发现',exact:true});await expect(batch.getByLabel('选择发现模型 model-0000',{exact:true})).toBeVisible();expect(calls).toBe(1);await batch.getByRole('button',{name:'关闭',exact:true}).click();
  expect(await live(request)).toEqual(before);
  await saveModelMapping(editor);await closeModelEditor(editor);
  let d=await live(request);const model=d.config.models.find((m:any)=>m.public_name==='picker-public');expect(model.channel_bindings[0].routes.map((r:any)=>r.downstream_name)).toEqual(['custom-model','model-1999']);
  const edit=async()=>{await page.locator('.pricing-workbench-table tbody tr').filter({hasText:'picker-public'}).getByRole('button',{name:'编辑',exact:true}).click();return page.getByRole('dialog',{name:'编辑模型与报价',exact:true});};
  await page.reload();editor=await edit();await field().fill('');await expect(panel).toContainText('共2000个');expect(calls).toBe(1);
  await page.screenshot({path:info.outputPath('desktop-picker.png'),fullPage:true});
  // Dropdown overlays the table without moving the other row, and fits viewport on mobile.
  const bounds=await panel.boundingBox();expect(bounds!.height).toBeLessThanOrEqual(320);expect(bounds!.y).toBeGreaterThanOrEqual(0);expect(bounds!.y+bounds!.height).toBeLessThanOrEqual(1000);
  await page.setViewportSize({width:390,height:844});await field().scrollIntoViewIfNeeded();await field().click();await expect(panel).toBeVisible();
  await expect.poll(async()=>{const b=await panel.boundingBox();return !!b&&b.x>=0&&b.x+b.width<=390&&b.y>=0&&b.y+b.height<=844;}).toBe(true);
  await page.screenshot({path:info.outputPath('mobile-picker.png'),fullPage:true});
  page.once('dialog',d=>d.accept());await editor.getByRole('button',{name:'取消',exact:true}).click();await page.setViewportSize({width:1440,height:1000});
  // New setting persists, and an invalid value cannot change live configuration.
  await page.getByRole('link',{name:'系统设置',exact:true}).click();await page.getByRole('button',{name:'模型发现',exact:true}).click();
  for (const width of [942, 1440, 390]) {
   await page.setViewportSize({width,height:width===390?844:974});
   const field=page.locator('.settings-discovery-field'),label=(await field.locator('span').boundingBox())!,input=(await field.locator('input').boundingBox())!,heading=(await page.getByRole('heading',{name:'下游模型发现',exact:true}).boundingBox())!;
   expect(label.y-heading.y-heading.height).toBeGreaterThanOrEqual(12);
   expect(input.y-label.y-label.height).toBe(8);expect(input.width).toBeLessThanOrEqual(160);
   expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
   await page.screenshot({path:info.outputPath(`discovery-settings-${width}.png`),fullPage:true,animations:'disabled'});
  }
  await page.setViewportSize({width:1440,height:1000});
  const ttl=page.getByLabel('下游模型发现缓存时间（分钟）',{exact:true});await expect(ttl).toHaveValue('20');await ttl.fill('0');await page.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(page.getByRole('alert')).toBeVisible();await ttl.fill('5');const savedSetting=page.waitForResponse(r=>r.url().endsWith('/api/admin/live/draft')&&r.request().method()==='PATCH');await page.getByRole('button',{name:'保存并生效',exact:true}).click();expect((await savedSetting).status()).toBe(200);await expect.poll(async()=>(await live(request)).config.settings.model_discovery_cache_minutes).toBe(5);await expect(page.getByRole('button',{name:'保存并生效',exact:true})).toBeDisabled();
  await page.reload();await page.getByRole('button',{name:'模型发现',exact:true}).click();await expect(ttl).toHaveValue('5');
  // Age session cache by 6 minutes; no wall-clock wait or paid calls.
  await page.evaluate(()=>{for(const k of Object.keys(sessionStorage))if(k.startsWith('prismgate.discovery.v1:')){const v=JSON.parse(sessionStorage.getItem(k)!);v.fetchedAt=Date.now()-360000;sessionStorage.setItem(k,JSON.stringify(v));}});
  fail=true;await page.goto('/admin/#models');await page.reload();editor=await edit();await field().fill('');await expect(panel).toContainText('共2000个');await expect(panel).toContainText('已保留旧清单');expect(calls).toBe(2);
  // Failed background refresh doesn't loop when focusing another row.
  await field(2).fill('');await expect(panel).toContainText('已保留旧清单');expect(calls).toBe(2);
  fail=false;empty=true;await panel.getByRole('button',{name:'刷新',exact:true}).click();await expect(panel).toContainText('共0个');expect(calls).toBe(3);
  await field(2).fill('manual-after-empty');await expect(panel).toContainText('使用手动输入：manual-after-empty');
  empty=false;await panel.getByRole('button',{name:'刷新',exact:true}).click();await expect.poll(()=>calls).toBe(4);await field(2).fill('model-0002');await expect(panel.getByRole('option',{name:'model-0002',exact:true})).toBeVisible();
  page.once('dialog',d=>d.accept());await editor.getByRole('button',{name:'取消',exact:true}).click();
  // Relevant saved channel settings invalidate cache, but cache stores no headers/key.
  d=await live(request);const current=d.config.channels.find((c:any)=>c.id===ch.id);const {id,route_identity_id,ip_rewrite,...body}=current;
  await write(request,'channels/'+ch.id,{...body,header_set:{'X-Cache-Test':'private-header-marker'},draft_revision:d.revision},'PATCH');
  await page.reload();editor=await edit();await field().fill('');await expect.poll(()=>calls).toBe(5);await expect(panel).toContainText('共2000个');
  const stored=await page.evaluate(()=>Object.keys(sessionStorage).filter(k=>k.startsWith('prismgate.discovery.v1:')).map(k=>sessionStorage.getItem(k)).join(''));
  expect(stored).not.toContain('private-header-marker');expect(stored).not.toContain(admin);expect(stored).not.toContain('local-discovery-');
  page.once('dialog',d=>d.accept());await editor.getByRole('button',{name:'取消',exact:true}).click();
  await page.getByRole('button',{name:'退出',exact:true}).click();expect(await page.evaluate(()=>Object.keys(sessionStorage).filter(k=>k.startsWith('prismgate.discovery.v1:')).length)).toBe(0);expect(errors).toEqual([]);
 }finally{hold=false;release?.();provider.closeAllConnections();await new Promise<void>(r=>provider.close(()=>r()));}
});

test('模型候选：无Key手填、切换渠道与登出丢弃在途结果',async({page,request})=>{
 test.setTimeout(45000);let release:(()=>void)|undefined,calls=0;
 const provider=createServer(async(req,res)=>{calls++;await new Promise<void>(r=>release=r);res.setHeader('content-type','application/json');res.end('{"data":[{"id":"old-channel-model"}]}');});
 await new Promise<void>(r=>provider.listen(0,'127.0.0.1',r));const a=provider.address();if(!a||typeof a==='string')throw Error('listen');
 try{
  const slow=await addChannel(request,'picker-slow',`http://127.0.0.1:${a.port}`),noKey=await addChannel(request,'picker-no-key',`http://127.0.0.1:${a.port}`,false);
  await login(page);await page.getByRole('button',{name:'新增模型',exact:true}).click();const editor=page.getByRole('dialog',{name:'新增模型映射',exact:true}),field=editor.getByLabel('渠道1目标模型1',{exact:true}),panel=page.locator('.model-target-panel');
  await editor.getByLabel('绑定渠道1',{exact:true}).selectOption(slow.id);await field.click();await expect.poll(()=>calls).toBe(1);
  await editor.getByLabel('绑定渠道1',{exact:true}).selectOption(noKey.id);await field.fill('manual-no-key');await expect(panel).toContainText('获取失败');expect(calls).toBe(1);release?.();await expect(panel.getByRole('option')).toHaveCount(0);await expect(field).toHaveValue('manual-no-key');
  // Clearing a session during an outstanding request must not restore its cached result.
  await editor.getByLabel('绑定渠道1',{exact:true}).selectOption(slow.id);await field.fill('');await expect(panel.getByRole('option',{name:'old-channel-model',exact:true})).toBeVisible();await panel.getByRole('button',{name:'刷新',exact:true}).click();await expect.poll(()=>calls).toBe(2);
  const finished=page.waitForResponse(r=>r.url().includes('/discover-models'));
  page.once('dialog',d=>d.accept());await editor.getByRole('button',{name:'取消',exact:true}).click();await page.getByRole('button',{name:'退出',exact:true}).click();release?.();await finished;
  // Wait for the API response, not an arbitrary sleep.
  await expect.poll(async()=>page.evaluate(()=>Object.keys(sessionStorage).filter(k=>k.startsWith('prismgate.discovery.v1:')).length)).toBe(0);
  await login(page);await page.getByRole('button',{name:'新增模型',exact:true}).click();await editor.getByLabel('绑定渠道1',{exact:true}).selectOption(slow.id);await field.click();await expect.poll(()=>calls).toBe(3);release?.();await expect(panel.getByRole('option',{name:'old-channel-model',exact:true})).toBeVisible();
 }finally{release?.();provider.closeAllConnections();await new Promise<void>(r=>provider.close(()=>r()));}
});
