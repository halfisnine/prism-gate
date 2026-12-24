import {test,expect} from './isolated-service';

const admin='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${admin}`};

test('渠道内模型搜索跨分页、限定当前关联、组合筛选及展开恢复，全选和只读布局',async({page,request},info)=>{
 test.setTimeout(90000);
 const live=async()=>(await(await request.get('/api/admin/live/draft',{headers})).json()).data;
 const write=async(path:string,data:unknown)=>{const r=await request.post('/api/admin/live/'+path,{headers,data});expect(r.status(),await r.text()).toBe(200);return(await r.json()).data;};
 let d=await live();const ids:string[]=[];
 for(let i=0;i<53;i++){
  d=await write('channels',{draft_revision:d.revision,name:`lookup-${String(i).padStart(2,'0')}`,adapter:i===51?'sub2api':'newapi',base_url:'https://lookup.example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[]});
  ids.push(d.config.channels.at(-1).id);
 }
 const binding=(channel_id:string,downstream_name:string,enabled=true)=>({association_id:'',channel_id,enabled,weight:1,routing_strategy:'round_robin',routes:[{target_route_id:'',downstream_name,enabled,weight:1},...(!enabled?[{target_route_id:'',downstream_name:'enabled-backup',enabled:true,weight:1}]:[])]});
 for(const [public_name,channel_bindings] of [
  ['Shared-Public',[binding(ids[0],'alpha-native'),binding(ids[51],'Only-Remote',false)]],
  ['Solo-Remote',[binding(ids[52],'special-downstream')]],
  ['Unrelated-Row',[binding(ids[0],'unrelated-target')]],
 ] as const){d=await write('models',{draft_revision:d.revision,public_name,protocols:['openai_chat'],channel_strategy:'round_robin',channel_bindings});}
 const before=await live(),writes:string[]=[],errors:string[]=[];
 page.on('pageerror',e=>errors.push(e.message));
 await page.goto('/admin/#channels');await page.getByLabel('管理员 Key',{exact:true}).fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();
 const groups=page.locator('.channel-groups > .channel-group'),modelSearch=page.getByLabel('搜索已挂载模型',{exact:true}),channelSearch=page.getByLabel('搜索渠道',{exact:true});
 const group=(name:string)=>groups.filter({has:page.getByLabel('选择渠道 '+name,{exact:true})});
 const tools=page.getByLabel('渠道批量操作',{exact:true});
 await expect(groups).toHaveCount(50);
 page.on('request',r=>{if(r.url().includes('/api/admin/live/')&&!['GET','HEAD'].includes(r.method()))writes.push(r.method()+' '+new URL(r.url()).pathname);});
 await group('lookup-00').getByRole('button',{name:'展开渠道 lookup-00',exact:true}).click();
 await expect(group('lookup-00').locator('tbody tr')).toHaveCount(2);
 await page.getByLabel('选择渠道 lookup-00',{exact:true}).check();

 await modelSearch.fill('ONLY-REMOTE');
 await expect(groups).toHaveCount(1);await expect(group('lookup-51')).toBeVisible();
 await expect(group('lookup-51').getByRole('button',{name:'收起渠道 lookup-51',exact:true})).toHaveAttribute('aria-expanded','true');
 await expect(group('lookup-51').locator('tbody')).toContainText('Shared-Public');
 await expect(group('lookup-51').locator('tbody')).toContainText('Only-Remote');
 await expect(group('lookup-51').locator('tbody')).toContainText('enabled-backup');
 await expect(group('lookup-51').locator('tbody')).not.toContainText('alpha-native');
 await expect(group('lookup-51').locator('.target-chip.disabled')).toContainText('Only-Remote');
 await expect(tools).toContainText('已选 1 个渠道（筛选外 1 个）');

 await modelSearch.fill('');await expect(groups).toHaveCount(50);
 await expect(group('lookup-00').getByRole('button',{name:'收起渠道 lookup-00',exact:true})).toHaveAttribute('aria-expanded','true');
 await expect(group('lookup-00').locator('tbody tr')).toHaveCount(2);

 await modelSearch.fill('shared-PUBLIC');await expect(groups).toHaveCount(2);
 await expect(group('lookup-00').locator('tbody tr')).toHaveCount(1);
 await expect(group('lookup-00').locator('tbody')).not.toContainText('Unrelated-Row');
 await expect(group('lookup-00').locator('.channel-table-caption')).toContainText('已挂载模型（2） · 匹配 1 个');
 await tools.getByRole('button',{name:'全选筛选结果（2）',exact:true}).click();
 await expect(page.getByLabel('选择渠道 lookup-00',{exact:true})).toBeChecked();
 await expect(page.getByLabel('选择渠道 lookup-51',{exact:true})).toBeChecked();
 await expect(tools.getByRole('button',{name:'批量删除（2）',exact:true})).toBeEnabled();

 await page.getByRole('button',{name:'newapi',exact:true}).click();
 await expect(groups).toHaveCount(1);await expect(group('lookup-00')).toBeVisible();
 await expect(tools.getByRole('button',{name:'全选筛选结果（1）',exact:true})).toBeEnabled();
 await page.getByRole('button',{name:'sub2api',exact:true}).click();
 await expect(groups).toHaveCount(1);await expect(group('lookup-51')).toBeVisible();
 await channelSearch.fill('lookup-00');await expect(groups).toHaveCount(0);await expect(page.getByText('未找到匹配的渠道或已挂载模型，请调整筛选条件。',{exact:true})).toBeVisible();
 await channelSearch.fill('lookup-51');await expect(group('lookup-51')).toBeVisible();
 await channelSearch.fill('');await page.getByRole('button',{name:'全部 (53)',exact:true}).click();
 await expect(groups).toHaveCount(2);

 await modelSearch.fill('does-not-exist');await expect(groups).toHaveCount(0);
 await expect(tools.getByRole('button',{name:'全选筛选结果（0）',exact:true})).toBeDisabled();
 await expect(tools).toContainText('已选 2 个渠道（筛选外 2 个）');
 await modelSearch.fill('  special-downstream  ');await expect(groups).toHaveCount(1);await expect(group('lookup-52').locator('tbody')).toContainText('Solo-Remote');
 await group('lookup-52').getByRole('button',{name:'收起渠道 lookup-52',exact:true}).click();
 await expect(group('lookup-52').locator('table')).toHaveCount(0);
 await modelSearch.fill('SPECIAL-DOWNSTREAM');await expect(group('lookup-52').locator('tbody tr')).toHaveCount(1);
 for(const width of [1440,390]){
  await page.setViewportSize({width,height:1000});expect(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth)).toBe(true);
  const channelBox=await channelSearch.boundingBox(),modelBox=await modelSearch.boundingBox();expect(channelBox).not.toBeNull();expect(modelBox).not.toBeNull();
  if(width===390)expect(modelBox!.y).toBeGreaterThanOrEqual(channelBox!.y+channelBox!.height);
  await page.screenshot({path:info.outputPath(`mapped-model-search-${width}.png`),fullPage:true});
 }
 await page.setViewportSize({width:1440,height:1000});await modelSearch.fill('');await expect(groups).toHaveCount(50);
 await page.getByRole('button',{name:'下一页',exact:true}).click();await expect(groups).toHaveCount(3);
 await expect(group('lookup-52').getByRole('button',{name:'展开渠道 lookup-52',exact:true})).toHaveAttribute('aria-expanded','false');
 await page.getByRole('button',{name:'上一页',exact:true}).click();await expect(groups).toHaveCount(50);
 await expect(group('lookup-00').locator('tbody tr')).toHaveCount(2);
 expect(await live()).toEqual(before);expect(writes).toEqual([]);expect(errors).toEqual([]);
});
