import {test, expect} from './isolated-service';
const admin='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${admin}`};

test('渠道协议和映射摘要紧凑单行，保留币种、缓存价及协议份额依据',async({page,request},info)=>{
  const live=async()=>(await(await request.get('/api/admin/live/draft',{headers})).json()).data;
  const write=async(path:string,data:unknown)=>{const r=await request.post('/api/admin/live/'+path,{headers,data});expect(r.status(),await r.text()).toBe(200);return(await r.json()).data;};
  let d=await live();
  const protocols=['openai_chat','openai_responses','anthropic_messages','gemini'];
  for(const [name,p] of [['列表精简主渠道',protocols],['列表精简Gemini',['gemini']]] as const)
    d=await write('channels',{draft_revision:d.revision,name,adapter:'newapi',base_url:'https://compact.example.test',enabled:true,protocols:p,timeouts:{},error_rules:[]});
  const [primary,other]=d.config.channels;
  for(const name of ['按次模型','按量模型','旧美元模型','未定价模型']){
    const token=name==='按量模型',legacy=name==='旧美元模型',unpriced=name==='未定价模型';
    d=await write('models',{
      draft_revision:d.revision,public_name:name,protocols:token?['gemini']:['openai_chat','gemini'],channel_strategy:'weighted',
      channel_bindings:[primary,other].map((c,i)=>({association_id:'',channel_id:c.id,enabled:true,weight:i?1:3,routing_strategy:token?'weighted':unpriced?'priority':'round_robin',routes:[
        {target_route_id:'',downstream_name:'very-long-native-model-name-without-line-breaks-'+name,enabled:true,weight:1},
        {target_route_id:'',downstream_name:'second-target-'+name,enabled:false,weight:1},
      ]})),
      pricing_enabled:!unpriced,
      ...(!unpriced?{price:token?{currency:'CNY',billing_type:'token',input_usd_per_million:'3.750000001',output_usd_per_million:'18.75',cache_read_usd_per_million:'0',cache_write_usd_per_million:'1.2'}:{...(legacy?{}:{currency:'CNY'}),billing_type:'request',usd_per_request:'0.12'}}:{}),
    });
  }
  const before=await live(),errors:string[]=[],writes:string[]=[];
  page.on('pageerror',e=>errors.push(e.message));
  page.on('request',r=>{if(r.url().includes('/api/admin/')&&!['GET','HEAD'].includes(r.method()))writes.push(r.method());});
  await page.goto('/admin/#channels');await page.getByLabel('管理员 Key',{exact:true}).fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();
  const group=page.locator('.channel-group').filter({hasText:primary.name}),protocol=group.locator('.channel-protocols');
  await expect(protocol).toHaveText('Chat · Responses · Claude · Gemini');
  expect(writes.splice(0)).toEqual(['POST']); // Successful login audit only.
  await expect(protocol).toHaveAttribute('title','OpenAI Chat / Responses / Claude Messages / Gemini');
  expect((await protocol.boundingBox())!.width).toBeLessThan(275);
  await group.getByRole('button',{name:`展开渠道 ${primary.name}`,exact:true}).click();
  const table=group.locator('.channel-mapping-table'),rows=table.locator('tbody tr');
  await expect(rows).toHaveCount(4);
  const requestRow=rows.filter({hasText:'按次模型'}),tokenRow=rows.filter({hasText:'按量模型'}),legacyRow=rows.filter({hasText:'旧美元模型'}),unpricedRow=rows.filter({hasText:'未定价模型'});
  await expect(requestRow.locator('td').nth(1)).toHaveText('0.12 元/次');
  await expect(requestRow.locator('td').nth(2)).toContainText('Chat 100.0%');
  await expect(requestRow.locator('td').nth(2)).toContainText('渠道加权');
  await expect(requestRow.locator('td').nth(2)).toContainText('目标轮询');
  await expect(tokenRow.locator('td').nth(1)).toContainText('输入 3.750000001');
  await expect(tokenRow.locator('td').nth(1)).toContainText('输出 18.75');
  await expect(tokenRow.locator('td').nth(1)).toContainText('缓存读 0');
  await expect(tokenRow.locator('td').nth(1)).toContainText('缓存写 1.2');
  await expect(tokenRow.locator('td').nth(1)).toContainText('元/百万 Token');
  await expect(tokenRow.locator('td').nth(2)).toContainText('Gemini 75.0%');
  await expect(tokenRow.locator('td').nth(2)).toContainText('目标加权');
  await expect(legacyRow.locator('td').nth(1)).toHaveText('0.12 美元/次');
  await expect(unpricedRow.locator('td').nth(1)).toHaveText('未配置定价');
  await expect(unpricedRow.locator('td').nth(2)).toContainText('目标优先级');
  await expect(requestRow.locator('.channel-routing-summary > span').first()).toHaveAttribute('title',/OpenAI Chat.*配置占比.*非实时流量/);
  for(const width of [1440,390]){
    await page.setViewportSize({width,height:1000});
    await expect(protocol).toHaveCSS('white-space','nowrap');
    expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    expect(await rows.locator('td').evaluateAll(cells=>cells.every(c=>getComputedStyle(c).whiteSpace==='nowrap'))).toBe(true);
    await expect(table.locator('.row-actions').first()).toHaveCSS('flex-wrap','nowrap');
    expect((await rows.first().boundingBox())!.height).toBeLessThanOrEqual(56);
    // Detect deliberate second lines as well as automatic text wrapping.
    for(const selector of ['.channel-model-identity','.channel-price-summary','.channel-routing-summary'])
      expect(await table.locator(selector).evaluateAll(items=>items.every(item=>{const boxes=Array.from(item.children).map(el=>el.getBoundingClientRect());return !boxes.length || Math.max(...boxes.map(b=>b.top))<Math.min(...boxes.map(b=>b.bottom))})), selector).toBe(true);
    // Prices and their unit share the same text line; overlap alone misses a
    // unit shifted down by the generic hint margin.
    expect(await tokenRow.locator('.channel-price-summary').evaluate(el=>{
      const tops=Array.from(el.children).map(c=>c.getBoundingClientRect().top);
      return Math.max(...tops)-Math.min(...tops);
    })).toBeLessThanOrEqual(1);
    await expect(table.locator('.target-chip.disabled').first()).toBeAttached();
    expect(await table.locator('.target-chip').first().textContent()).toContain('very-long-native-model-name-without-line-breaks');
    await page.screenshot({path:info.outputPath(`compact-channel-${width}.png`),fullPage:true});
    const scroller=group.locator('.table-scroll');await scroller.evaluate(e=>e.scrollLeft=e.scrollWidth);
    await requestRow.getByRole('button',{name:'路由预览',exact:true}).click();
    const preview=page.getByRole('dialog',{name:'路由分配预览',exact:true});await expect(preview).toBeVisible();await preview.getByRole('button',{name:'关闭',exact:true}).click();
    await scroller.evaluate(e=>e.scrollLeft=0);
  }
  expect(writes).toEqual([]);expect(errors).toEqual([]);expect(await live()).toEqual(before);
});
