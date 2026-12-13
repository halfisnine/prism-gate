import {test, expect, type APIRequestContext, type Page} from './isolated-service';
import {writeFile} from 'node:fs/promises';
import {saveModelPricing, closeModelEditor} from './model-editor-helpers';

const admin='foundation-test-admin-'+'a'.repeat(32), headers={Authorization:`Bearer ${admin}`};
async function live(r:APIRequestContext){return (await(await r.get('/api/admin/live/draft',{headers})).json()).data;}
async function write(r:APIRequestContext,path:string,data:unknown,method='POST'){
  const res=await r.fetch('/api/admin/live/'+path,{headers,data,method});
  expect(res.status(),await res.text()).toBe(200);return (await res.json()).data;
}
const content=(ratio=1)=>JSON.stringify({success:true,group_ratio:{default:1},data:[
  {model_name:'[premium]gemini-4-carbon',quota_type:0,model_ratio:600,completion_ratio:5,cache_ratio:0.1,audio_ratio:ratio,enable_groups:['default'],supported_endpoint_types:['openai','gemini']},
  {model_name:'audio-zero',billing_mode:'tiered_expr',billing_expr:'tier("base",p*200+c*400+ai*0+ao*600)',enable_groups:['default']},
]});
async function setup(r:APIRequestContext){
  let d=await live(r);
  d=await write(r,'channels',{draft_revision:d.revision,name:'音频来源',adapter:'newapi',base_url:'https://example.test',enabled:true,protocols:['openai_chat','gemini'],timeouts:{},error_rules:[]});
  const ch=d.config.channels.at(-1).id;
  d=await write(r,`channels/${ch}/pricing-source`,{draft_revision:d.revision,source:{mode:'import',group:'default',units_per_cny:'200',display_multiplier:'1'}},'PUT');
  const snapshot=await write(r,`channels/${ch}/pricing-snapshots`,{draft_revision:d.revision,content:content()});return {d,ch,snapshot};
}
async function login(p:Page,section='channels'){await p.goto('/admin/#'+section);await p.getByLabel('管理员 Key').fill(admin);await p.getByRole('button',{name:'登录',exact:true}).click();}

test('音频来源按量识别，批量生成含音频报价，来源变化保护与保存导出',async({page,request},info)=>{
  const {d,ch,snapshot}=await setup(request);
  expect(snapshot.items[0]).toMatchObject({billing_kind:'token',input:'6',output:'30',cache_read:'0.6',audio_input:'6'});
  expect(snapshot.items[0].audio_output).toBeUndefined();
  await login(page);await page.getByRole('button',{name:'批量映射 音频来源',exact:true}).click();
  const modal=page.getByRole('dialog',{name:'批量映射定价',exact:true});
  await modal.getByRole('button',{name:'从价格目录添加',exact:true}).click();
  await expect(modal.locator('.batch-row')).toHaveCount(2);
  const carbon=modal.locator('.batch-row').filter({hasText:'[premium]gemini-4-carbon'});
  await expect(carbon.locator('.batch-source-price [data-price-field="audio_input"]')).toContainText('6');
  await expect(carbon.locator('.batch-source-price [data-price-field="audio_output"]')).toContainText('未提供');
  await modal.getByRole('button',{name:'高级设置',exact:true}).click();await modal.getByLabel('批量建议系数',{exact:true}).fill('1.5');
  await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();
  await expect(carbon.getByLabel('正式计费方式',{exact:true})).toHaveValue('token');
  await expect(carbon.getByLabel('音频输入正式报价',{exact:true})).toHaveValue('9');
  await expect(carbon.getByLabel('启用音频输出报价',{exact:true})).not.toBeChecked();
  expect(await live(request)).toEqual(d);
  for(const width of [1440,390]){
    await page.setViewportSize({width,height:1000});
    expect(await modal.locator('.batch-row > td').evaluateAll(es=>es.every(e=>getComputedStyle(e).whiteSpace==='nowrap'))).toBe(true);
    await page.screenshot({path:info.outputPath(`audio-batch-${width}.png`),fullPage:true});
  }
  // A refreshed source must not replace local prices or silently pass old provenance.
  await write(request,`channels/${ch}/pricing-snapshots`,{draft_revision:d.revision,content:content(2)});
  await modal.getByRole('button',{name:'保存并生效',exact:true}).click();
  await expect(modal.getByRole('alert')).toContainText('快照已变化');
  await expect(carbon.getByLabel('音频输入正式报价',{exact:true})).toHaveValue('9');expect(await live(request)).toEqual(d);
  await modal.getByRole('button',{name:'刷新来源价格',exact:true}).click();
  await expect(carbon.locator('.batch-source-price [data-price-field="audio_input"]')).toContainText('12');
  await expect(carbon.getByLabel('音频输入正式报价',{exact:true})).toHaveValue('9');
  page.once('dialog',x=>x.accept());await modal.getByRole('button',{name:'按来源生成报价',exact:true}).click();
  await expect(carbon.getByLabel('音频输入正式报价',{exact:true})).toHaveValue('18');
  await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);
  const saved=await live(request),model=saved.config.models.find((m:any)=>m.public_name==='[premium]gemini-4-carbon');
  const price=saved.config.prices.find((p:any)=>p.model_id===model.id);
  expect(price).toMatchObject({audio_input_usd_per_million:'18',input_usd_per_million:'9',output_usd_per_million:'45'});
  expect(price.audio_output_usd_per_million).toBeUndefined();expect(price.reference_evidence.suggested.audio_input).toBe('18');
  const quotes=(await(await request.get('/api/pricing')).json()).data;
  await writeFile(info.outputPath('audio-export.json'),JSON.stringify(quotes));
  expect(quotes.find((p:any)=>p.model_name===model.public_name).billing_expr).toBe('tier("base", p * 9 + c * 45 + cr * 0.9 + ai * 18)');
});

test('单模型音频报价开关、显式零值与重新读取，映射不变',async({page,request},info)=>{
  const {ch}=await setup(request);let d=await live(request);
  d=await write(request,'models',{draft_revision:d.revision,public_name:'音频模型',channel_id:ch,protocols:['openai_chat'],routing_strategy:'round_robin',routes:[{target_route_id:'',downstream_name:'audio-zero',enabled:true,weight:1}],pricing_enabled:false});
  const original=d.config.models.at(-1);
  await login(page,'models');await page.getByRole('button',{name:'参考定价 音频模型',exact:true}).click();
  let editor=page.locator('.model-composer-dialog');
  await editor.getByRole('button',{name:'按来源生成报价',exact:true}).click();
  await expect(editor.getByLabel('模型音频输入报价',{exact:true})).toHaveValue('0');
  await expect(editor.getByLabel('模型音频输出报价',{exact:true})).toHaveValue('3');
  await expect(editor.getByRole('switch',{name:'启用音频输入报价',exact:true})).toBeChecked();
  await saveModelPricing(editor);await closeModelEditor(editor);
  await page.getByRole('button',{name:'参考定价 音频模型',exact:true}).click();editor=page.locator('.model-composer-dialog');
  await expect(editor.getByLabel('模型音频输入报价',{exact:true})).toHaveValue('0');
  await editor.getByRole('switch',{name:'启用音频输出报价',exact:true}).uncheck();
  await saveModelPricing(editor);
  const saved=await live(request),price=saved.config.prices.find((p:any)=>p.model_id===original.id);
  expect(price.audio_input_usd_per_million).toBe('0');expect(price.audio_output_usd_per_million).toBeUndefined();
  expect(saved.config.models.find((m:any)=>m.id===original.id).channel_bindings).toEqual(original.channel_bindings);
  const quote=(await(await request.get('/api/pricing')).json()).data.find((p:any)=>p.model_name==='音频模型');
  expect(quote.billing_expr).toContain('ai * 0');expect(quote.billing_expr).not.toContain('ao *');
  await page.screenshot({path:info.outputPath('audio-single.png'),fullPage:true});
});

test('手动音频报价无来源可保存，取消计费切换保留音频输入',async({page,request})=>{
  await setup(request);await login(page);await page.getByRole('button',{name:'批量映射 音频来源',exact:true}).click();
  const modal=page.getByRole('dialog',{name:'批量映射定价',exact:true});
  await modal.getByText('手工输入目标模型（尚未验证调用权限）',{exact:true}).click();await modal.getByLabel('批量目标模型',{exact:true}).fill('manual-audio');await modal.getByRole('button',{name:'添加手工目标',exact:true}).click();
  const row=modal.locator('.batch-row').first();await row.getByLabel('正式计费方式',{exact:true}).selectOption('token');
  await row.getByLabel('输入正式报价',{exact:true}).fill('1');await row.getByLabel('输出正式报价',{exact:true}).fill('2');
  await row.getByLabel('启用音频输入报价',{exact:true}).check();await row.getByLabel('音频输入正式报价',{exact:true}).fill('0');
  await row.getByLabel('启用音频输出报价',{exact:true}).check();await row.getByLabel('音频输出正式报价',{exact:true}).fill('4');
  page.once('dialog',x=>x.dismiss());await row.getByLabel('正式计费方式',{exact:true}).selectOption('request');await expect(row.getByLabel('音频输出正式报价',{exact:true})).toHaveValue('4');
  await modal.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(modal).toHaveCount(0);
  const saved=await live(request);expect(saved.config.prices[0]).toMatchObject({audio_input_usd_per_million:'0',audio_output_usd_per_million:'4'});
  await page.getByRole('link',{name:'模型与报价',exact:true}).click();
  await page.getByRole('button',{name:'编辑报价 manual-audio',exact:true}).click();
  await expect(page.getByLabel('manual-audio 音频输出报价',{exact:true})).toHaveValue('4');
  await page.getByLabel('选择报价模型 manual-audio',{exact:true}).check();
  await page.getByRole('button',{name:'批量改价 1',exact:true}).click();
  const bulk=page.getByRole('dialog',{name:'批量改价',exact:true});
  await bulk.getByLabel('调整哪项报价',{exact:true}).selectOption('all');
  await bulk.getByLabel('怎么调整',{exact:true}).selectOption('multiply');
  await bulk.getByLabel('批量数值',{exact:true}).fill('2');
  await bulk.getByRole('button',{name:'计算预览',exact:true}).click();
  await expect(bulk.locator('.batch-preview-table tbody tr td:nth-child(2) div')).toHaveCount(4);
  await bulk.getByRole('button',{name:'保存并生效',exact:true}).click();
  await expect(bulk).toHaveCount(0);
  expect((await live(request)).config.prices[0]).toMatchObject({input_usd_per_million:'2',output_usd_per_million:'4',audio_input_usd_per_million:'0',audio_output_usd_per_million:'4'});
});
