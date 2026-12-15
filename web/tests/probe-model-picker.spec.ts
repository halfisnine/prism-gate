import {test,expect,type APIRequestContext,type Page} from './isolated-service';
import {createServer,type ServerResponse} from 'node:http';
const admin='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${admin}`};
async function live(r:APIRequestContext){return(await(await r.get('/api/admin/live/draft',{headers})).json()).data;}
async function write(r:APIRequestContext,path:string,data:unknown){const response=await r.post('/api/admin/live/'+path,{headers,data});expect(response.status(),await response.text()).toBe(200);return(await response.json()).data;}
async function setup(r:APIRequestContext,url:string){let d=await live(r);d=await write(r,'channels',{draft_revision:d.revision,name:'拨测选择渠道',adapter:'newapi',base_url:url,enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});const ch=d.config.channels.at(-1).id;await write(r,'keys/import',{draft_revision:d.revision,channel_id:ch,format:'single',content:'local-picker-probe-key',name:'拨测选择Key'});return live(r);}
async function open(p:Page,entry='channel'){
 await p.goto('/admin/#channels');await p.getByLabel('管理员 Key',{exact:true}).fill(admin);await p.getByRole('button',{name:'登录',exact:true}).click();
 if(entry==='channel')await p.getByRole('button',{name:'测试渠道 拨测选择渠道',exact:true}).click();
 else{
  await p.locator('.channel-group').filter({hasText:'拨测选择渠道'}).getByRole('button',{name:'渠道设置',exact:true}).click();
  if(entry==='key'){
   await p.getByRole('button',{name:'凭据与 Key 池',exact:true}).click();await p.getByRole('button',{name:'拨测 拨测选择Key',exact:true}).click();
  }else {await p.getByRole('button',{name:'基本配置',exact:true}).click();await p.getByRole('button',{name:'测试本次编辑',exact:true}).click();}
 }
 if(entry!=='key')await p.getByRole('dialog',{name:'选择拨测 Key',exact:true}).locator('.target-probe-key').first().click();
 return p.getByRole('dialog',{name:'Key 拨测',exact:true});
}
for(const entry of ['channel','key','candidate'])test(`${entry}拨测支持下拉搜索、完整清单、手填及忙碌锁定`,async({page,request},info)=>{
 let discoveries=0,hold=true,held:ServerResponse|undefined;const seen:any[]=[],errors:string[]=[];page.on('pageerror',e=>errors.push(e.message));
 const reply=(res:ServerResponse)=>{res.setHeader('content-type','application/json');res.end(JSON.stringify({choices:[{message:{content:'本地拨测成功'},finish_reason:'stop'}],usage:{prompt_tokens:1,completion_tokens:1}}));};
 const provider=createServer((req,res)=>{
  if(req.method==='GET'){discoveries++;res.setHeader('content-type','application/json');res.end(JSON.stringify({data:[{id:'deepseek-3.2'},{id:'claude-sonnet-4'},{id:'gemini-test'}]}));return;}
  let raw='';req.on('data',c=>raw+=c);req.on('end',()=>{seen.push(JSON.parse(raw));if(hold)held=res;else reply(res);});
 });
 await new Promise<void>(r=>provider.listen(0,'127.0.0.1',r));const a=provider.address();if(!a||typeof a==='string')throw Error('listen');
 try{
  const before=await setup(request,`http://127.0.0.1:${a.port}`),modal=await open(page,entry),field=modal.getByRole('combobox',{name:'拨测下游模型',exact:true}),arrow=modal.getByRole('button',{name:'展开拨测下游模型候选模型',exact:true}),panel=page.locator('.model-target-panel');
  expect(discoveries).toBe(0);expect(seen).toEqual([]);await arrow.click();await expect(panel.getByRole('option')).toHaveCount(3);expect(discoveries).toBe(1);
  await panel.getByRole('option',{name:'deepseek-3.2',exact:true}).click();await expect(field).toHaveValue('deepseek-3.2');await arrow.click();await expect(panel.getByRole('option')).toHaveCount(3);await field.fill('claude');await expect(panel.getByRole('option')).toHaveCount(1);await field.press('ArrowDown');await field.press('Enter');await expect(field).toHaveValue('claude-sonnet-4');await expect(panel).toHaveCount(0);
  for(const width of [1440,942,390]){await page.setViewportSize({width,height:1000});await arrow.click();await expect(panel.getByRole('option')).toHaveCount(3);const b=(await panel.boundingBox())!;expect(b.x).toBeGreaterThanOrEqual(0);expect(b.x+b.width).toBeLessThanOrEqual(width);expect(b.y+b.height).toBeLessThanOrEqual(1000);if(width>390){const protocol=(await modal.getByLabel('拨测协议',{exact:true}).boundingBox())!,model=(await field.boundingBox())!;expect(model.y).toBe(protocol.y);expect(model.height).toBe(protocol.height);}await page.screenshot({path:info.outputPath(`probe-picker-${width}.png`)});await field.press('Escape');}
  await page.setViewportSize({width:1440,height:1000});await modal.getByLabel('响应方式',{exact:true}).selectOption('json');await modal.getByLabel('测试内容',{exact:true}).fill('验证下拉选择');await arrow.click();await modal.getByRole('button',{name:'开始拨测',exact:true}).click();await expect.poll(()=>seen.length).toBe(1);await expect(field).toBeDisabled();await expect(arrow).toBeDisabled();await expect(modal.getByLabel('拨测协议',{exact:true})).toBeDisabled();await expect(panel).toHaveCount(0);expect(seen[0].model).toBe('claude-sonnet-4');reply(held!);held=undefined;await expect(modal.getByLabel('拨测结果')).toContainText('拨测成功');await expect(field).toBeEnabled();
  hold=false;await field.fill('custom-not-listed');await expect(panel).toContainText('没有匹配模型');await panel.getByRole('button',{name:'使用手动输入：custom-not-listed',exact:true}).click();await modal.getByLabel('响应方式',{exact:true}).selectOption('json');await modal.getByLabel('测试内容',{exact:true}).fill('验证手动填写');await modal.getByRole('button',{name:'开始拨测',exact:true}).click();await expect(modal.getByLabel('拨测结果')).toContainText('拨测成功');expect(seen.map(x=>x.model)).toEqual(['claude-sonnet-4','custom-not-listed']);expect(discoveries).toBe(1);expect(await live(request)).toEqual(before);expect(errors).toEqual([]);
 }finally{held?.destroy();provider.closeAllConnections();await new Promise<void>(r=>provider.close(()=>r()));}
});
test('拨测模型发现失败及空清单仍可手填、刷新不覆盖输入',async({page,request})=>{
 let fail=true,discoveries=0;
 const provider=createServer((req,res)=>{if(req.method==='GET'){discoveries++;res.setHeader('content-type','application/json');res.writeHead(fail?503:200);res.end(fail?'{}':'{"data":[]}');return;}let raw='';req.on('data',c=>raw+=c);req.on('end',()=>{expect(JSON.parse(raw).model).toBe('manual-after-error');res.setHeader('content-type','application/json');res.end('{"choices":[{"message":{"content":"手填成功"},"finish_reason":"stop"}]}');});});
 await new Promise<void>(r=>provider.listen(0,'127.0.0.1',r));const a=provider.address();if(!a||typeof a==='string')throw Error('listen');
 try{
  const before=await setup(request,`http://127.0.0.1:${a.port}`),modal=await open(page),field=modal.getByLabel('拨测下游模型',{exact:true}),panel=page.locator('.model-target-panel');
  await field.fill('manual-after-error');await expect(panel).toContainText('获取失败');await expect(field).toHaveValue('manual-after-error');fail=false;await panel.getByRole('button',{name:'刷新',exact:true}).click();await expect(panel).toContainText('共0个');await expect(field).toHaveValue('manual-after-error');expect(discoveries).toBe(2);await field.press('Escape');
  await modal.getByLabel('响应方式',{exact:true}).selectOption('json');await modal.getByRole('button',{name:'开始拨测',exact:true}).click();await expect(modal.locator('.test-answer')).toContainText('手填成功');expect(await live(request)).toEqual(before);
 }finally{provider.closeAllConnections();await new Promise<void>(r=>provider.close(()=>r()));}
});
