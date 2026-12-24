import {createServer} from 'node:http';
import {test,expect} from './isolated-service';
import {quoteSources,saveMapping} from './pricing-source-helpers';

const key='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${key}`};

for(const catalog of [false,true]) test(`已映射${catalog?'价格目录':'渠道发现'}带入多对外名称及正式价，重复保留编辑、只保存目标报价`,async({page,request},info)=>{
 test.setTimeout(90000);
 const names=['native-shared','native-extra','native-tiered','native-unpriced','native-usd','fresh','foreign-only'];
 let providerCalls=0;
 const provider=createServer((_req,res)=>{providerCalls++;res.setHeader('Content-Type','application/json');res.end(JSON.stringify({data:names.map(id=>({id}))}));});
 await new Promise<void>(r=>provider.listen(0,'127.0.0.1',r));const address=provider.address();if(!address||typeof address==='string')throw Error('provider');
 try{
 const live=async()=>(await(await request.get('/api/admin/live/draft',{headers})).json()).data;
 const write=async(path:string,data:unknown,method='POST')=>{const r=await request.fetch('/api/admin/live/'+path,{headers,data,method});expect(r.status(),await r.text()).toBe(200);return(await r.json()).data;};
 let d=await live();const channels:string[]=[];
 for(const name of ['带入渠道','其他渠道']){d=await write('channels',{draft_revision:d.revision,name,adapter:'newapi',base_url:`http://127.0.0.1:${address.port}`,enabled:true,protocols:['openai_chat','openai_responses'],timeouts:{},error_rules:[]});channels.push(d.config.channels.at(-1).id);}
 const binding=(channel_id:string,targets:string[],enabled=true)=>({channel_id,enabled,weight:3,routing_strategy:'weighted',routes:targets.map((downstream_name,i)=>({downstream_name,enabled:enabled||i>0,weight:i+2}))});
 const created:any[]=[];
 for(const [public_name,channel_bindings] of [
  ['已改名甲',[binding(channels[0],['native-shared','native-extra'],false),binding(channels[1],['other-native'])]],
  ['已改名乙',[binding(channels[0],['native-shared'])]],
  ['阶梯对外名',[binding(channels[0],['native-tiered'])]],
  ['尚未定价',[binding(channels[0],['native-unpriced'])]],
  ['美元旧报价',[binding(channels[0],['native-usd'])]],
  ['其他渠道对外名',[binding(channels[1],['native-shared','foreign-only'])]],
 ] as const){
  d=await write('models',{draft_revision:d.revision,public_name,channel_bindings,protocols:['openai_chat','openai_responses'],channel_strategy:'weighted',...(public_name==='美元旧报价'?{pricing_enabled:true,price:{billing_type:'request',usd_per_request:'0.75',free_confirmed:false}}:{})});created.push(d.config.models.at(-1));
 }
 const formal=(extra:object)=>({billing_type:'request',input:null,output:null,cache_read:null,cache_write:null,per_request:'0.125',free_confirmed:false,...extra});
 for(let i=0;i<3;i++){
  const m=created[i],bs=m.channel_bindings;
  const reference={billing_type:i===0?'request':'token',multiplier:'1.5',targets:bs.flatMap((b:any)=>b.routes.map((t:any,j:number)=>({association_id:b.association_id,target_id:t.target_route_id,enabled:j===0,weight:String(j+2),multiplier:i===0?'2':'3'})))};
  const price=i===0?formal({}):i===1?formal({billing_type:'token',input:'2.5',output:'12.5',per_request:null,cache_read:'0',cache_write:'3.125',cache_write_1h:'5',cache_write_12h:'7',audio_input:'1',audio_output:'2'}):formal({billing_type:'token',input:null,output:null,per_request:null,tiered:{basis:'context_length',tiers:[{up_to:100000,input:'1',output:'2',cache_read:'0',free_confirmed:false},{up_to:null,input:'3',output:'6',cache_read:'0.3',free_confirmed:false}]}});
  await write(`models/${m.id}/reference`,{draft_revision:d.revision,reference,price},'PUT');d=await live();
 }
 await write('keys/import',{draft_revision:d.revision,channel_id:channels[0],format:'single',content:'fake-local-mapped-test'});d=await live();
 d=await write(`channels/${channels[0]}/pricing-source`,{draft_revision:d.revision,source:{mode:'import',group:'default',units_per_cny:'1',display_multiplier:'1'}},'PUT');
 await write(`channels/${channels[0]}/pricing-snapshots`,{draft_revision:d.revision,content:JSON.stringify({success:true,group_ratio:{default:1},data:names.map(model_name=>({model_name,quota_type:1,model_price:9,enable_groups:['default']}))})});
 const before=await live();
 await page.goto('/admin/#channels');await page.getByLabel('管理员 Key',{exact:true}).fill(key);await page.getByRole('button',{name:'登录',exact:true}).click();
 await page.getByRole('button',{name:'批量映射 带入渠道',exact:true}).click();
 const batch=page.getByRole('dialog',{name:'批量映射定价',exact:true});
 const add=async(targets:string[],mapping='mapped')=>{
  await batch.getByRole('button',{name:catalog?'从价格目录添加':'从渠道发现选择',exact:true}).click();
  const modal=page.getByRole('dialog',{name:catalog?'价格目录模型选择':'下游模型发现',exact:true});
  await modal.getByLabel('当前渠道映射筛选',{exact:true}).selectOption(mapping);
  if(mapping==='mapped'){
   const row=modal.locator('tbody > tr').filter({has:page.getByLabel((catalog?'选择目录模型 ':'选择发现模型 ')+'native-shared',{exact:true})});
   await expect(row).toContainText('已改名甲');await expect(row).toContainText('已改名乙');await expect(row).not.toContainText('其他渠道对外名');
   await expect(modal.getByLabel((catalog?'选择目录模型 ':'选择发现模型 ')+'foreign-only',{exact:true})).toHaveCount(0);
  }
  for(const name of targets)await modal.getByLabel((catalog?'选择目录模型 ':'选择发现模型 ')+name,{exact:true}).check();
  await modal.getByRole('button',{name:catalog?'将所选加入批量列表':'将所选加入目标路由',exact:true}).click();
 };
 await add(['native-shared','native-extra','native-tiered','native-unpriced','native-usd']);
 const rows=batch.locator('.batch-row');await expect(rows).toHaveCount(6);
 // The shared downstream expands to two public models; the first shares its quote with another target.
 await expect(batch.getByLabel('批量对外名字1',{exact:true})).toHaveValue('已改名甲');await expect(batch.getByLabel('批量对外名字2',{exact:true})).toHaveValue('已改名乙');
 await expect(batch.getByLabel('批量对外名字3',{exact:true})).toHaveValue('已改名甲');
 const first=rows.nth(0),second=rows.nth(1),tier=rows.nth(3),unpriced=rows.nth(4),usd=rows.nth(5);
 await expect(first.getByLabel('按次正式报价',{exact:true})).toHaveValue('0.125');await expect(first.getByLabel('报价倍率1',{exact:true})).toHaveValue('2');
 await expect(first.getByLabel('批量同名处理1',{exact:true})).toHaveValue('weighted');
 await expect(first.locator('.batch-protocol-cell')).toContainText('Responses');
 await expect(second.getByLabel('输入正式报价',{exact:true})).toHaveValue('2.5');await expect(second.getByLabel('输出正式报价',{exact:true})).toHaveValue('12.5');
 await expect(second.getByLabel('缓存读正式报价',{exact:true})).toHaveValue('0');await expect(second.getByLabel('缓存写·1小时正式报价',{exact:true})).toHaveValue('5');await expect(second.getByLabel('缓存写·12小时正式报价',{exact:true})).toHaveValue('7');await expect(second.getByLabel('音频输入正式报价',{exact:true})).toHaveValue('1');
 await expect(tier.getByLabel('报价形式',{exact:true})).toHaveValue('tiered');await tier.getByText('编辑阶梯·2档',{exact:true}).click();await expect(tier.getByLabel('第2档输入报价',{exact:true})).toHaveValue('3');
 await expect(unpriced.locator('.batch-current-price')).toHaveText('未定价');await expect(unpriced.getByLabel('按次正式报价',{exact:true})).toHaveValue('');
 await expect(usd.locator('.batch-current-price')).toHaveText('0.75 美元/次');await expect(usd.getByLabel('按次正式报价',{exact:true})).toHaveValue('');
 const sources=await quoteSources(batch,'已改名甲');await expect(sources.getByLabel(`价格权重 已改名甲 ${channels[0]} native-shared`,{exact:true})).toHaveValue('2');await expect(sources.getByLabel(`来源倍率 已改名甲 ${channels[0]} native-shared`,{exact:true})).toHaveValue('2');
 expect(await live()).toEqual(before);
 await first.getByLabel('按次正式报价',{exact:true}).fill('0.234567891');
 await add(['native-shared','native-extra']);await expect(rows).toHaveCount(6);await expect(first.getByLabel('按次正式报价',{exact:true})).toHaveValue('0.234567891');
 // Remove and reimport one mapped row without altering other edited model groups.
 await second.getByRole('button',{name:'移除候选 native-shared',exact:true}).click();await expect(rows).toHaveCount(5);await add(['native-shared']);await expect(rows).toHaveCount(6);
 const last=rows.last();await expect(last.getByLabel('输入正式报价',{exact:true})).toHaveValue('2.5');await expect(first.getByLabel('按次正式报价',{exact:true})).toHaveValue('0.234567891');
 for(const width of [1440,390]){await page.setViewportSize({width,height:1000});expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);await page.screenshot({path:info.outputPath(`mapped-edit-${width}.png`),fullPage:true});}
 await page.setViewportSize({width:1440,height:1000});
 // Only the explicitly edited quote is submitted. Existing mapping/reference IDs and states remain intact.
 await saveMapping(batch);await expect(batch).toBeHidden();const saved=await live();
 expect(saved.config.models).toEqual(before.config.models);expect(saved.config.channels).toEqual(before.config.channels);
 for(const p of before.config.prices){const actual=saved.config.prices.find((x:any)=>x.model_id===p.model_id);if(p.model_id===created[0].id)expect(actual.usd_per_request).toBe('0.234567891');else expect(actual).toEqual(p);}
 expect(saved.config.models.some((m:any)=>names.includes(m.public_name))).toBe(false);
 expect(providerCalls).toBe(catalog?0:1);
 // Reopen from the same source and receive the newly saved value.
 await page.getByRole('button',{name:'批量映射 带入渠道',exact:true}).click();await add(['native-shared']);await expect(rows.first().getByLabel('按次正式报价',{exact:true})).toHaveValue('0.234567891');
 }finally{provider.closeAllConnections();await new Promise<void>(r=>provider.close(()=>r()));}
});
