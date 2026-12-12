import {test, expect} from './isolated-service';
const admin='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${admin}`};

test('多模型渠道摘要限制高度、保留完整名字与比例、展开滚动并可双入口收起',async({page,request},info)=>{
  const live=async()=>(await(await request.get('/api/admin/live/draft',{headers})).json()).data;
  let d=await live();
  const write=async(path:string,data:unknown)=>{const r=await request.post('/api/admin/live/'+path,{headers,data});expect(r.status(),await r.text()).toBe(200);return(await r.json()).data;};
  d=await write('channels',{draft_revision:d.revision,name:'高密度模型渠道',adapter:'newapi',base_url:'https://summary.example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});
  const ch=d.config.channels[0];
  for(let n=0;n<24;n++)d=await write('models',{draft_revision:d.revision,public_name:`summary-${String(n).padStart(2,'0')}-long-name-for-model-and-target`,protocols:['openai_chat'],channel_id:ch.id,routing_strategy:'round_robin',routes:[{target_route_id:'',downstream_name:'target-'+n,enabled:true,weight:1}],pricing_enabled:false});
  const before=await live();
  await page.goto('/admin/#models');await page.getByLabel('管理员 Key').fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();
  await page.getByRole('button',{name:/按渠道聚合巡检/}).click();
  const group=page.locator('.inspection-channel').filter({hasText:ch.name}),head=group.locator('.inspection-channel-head'),chips=group.locator('.inspection-model-chips'),detail=group.locator('.inspection-channel-detail');
  const expand=group.getByRole('button',{name:`查看渠道 ${ch.name} 的本页 24 个模型`,exact:true}),arrow=group.getByRole('button',{name:`展开模型渠道 ${ch.name}`,exact:true});
  for(const width of [1440,390]){
    await page.setViewportSize({width,height:844});
    if(width===390) await expect.poll(async()=>{const box=(await page.locator('.sidebar').boundingBox())!;return box.x+box.width;}).toBeLessThanOrEqual(1);
    await expect(chips.locator(':scope > span')).toHaveCount(2);await expect(expand).toHaveText('展开 · 本页 24 个');
    await expect(chips.locator(':scope > span').first()).toHaveAttribute('title',/summary-\d{2}-long-name-for-model-and-target · 100\.0% 配置比例/);
    await expect(detail).not.toBeVisible();expect((await head.boundingBox())!.height).toBeLessThanOrEqual(width===1440?110:210);
    expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);
    await page.screenshot({path:info.outputPath(`channel-summary-${width}.png`)});
    await expand.click();await expect(detail).toBeVisible();await expect(arrow).toHaveAttribute('aria-expanded','true');
    await expect(detail.locator('.inspection-model-card')).toHaveCount(24);
    expect(await detail.evaluate(e=>e.scrollHeight>e.clientHeight)).toBe(true);expect((await detail.boundingBox())!.height).toBeLessThanOrEqual(461);
    await detail.locator('.inspection-model-card').last().scrollIntoViewIfNeeded();await expect(detail.locator('.inspection-model-card').last()).toContainText('target-23');
    await page.screenshot({path:info.outputPath(`channel-summary-expanded-${width}.png`)});
    await arrow.click();await expect(detail).not.toBeVisible();await expect(expand).toHaveAttribute('aria-expanded','false');
    await arrow.click();await expect(detail).toBeVisible();await expand.click();await expect(detail).not.toBeVisible();
  }
  expect(await live()).toEqual(before);
});
