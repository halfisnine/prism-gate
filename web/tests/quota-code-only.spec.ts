import {test,expect} from './isolated-service';
const admin='foundation-test-admin-'+'a'.repeat(32),headers={Authorization:`Bearer ${admin}`};

test('可信业务码可独立识别：拒绝仅状态、纯测试、保存重读及消息AND',async({page,request},info)=>{
 const live=async()=>(await(await request.get('/api/admin/live/draft',{headers})).json()).data;
 let d=await live();const create=await request.post('/api/admin/live/channels',{headers,data:{draft_revision:d.revision,name:'code-only-channel',adapter:'sub2api',base_url:'https://quota-code.example.test',enabled:true,protocols:['openai_chat'],timeouts:{},error_rules:[],ip_rewrite:{enabled:false,headers:['X-Real-IP','X-Forwarded-For'],addresses:[],rebind_keys:[]}}});expect(create.status(),await create.text()).toBe(200);
 d=await live();const ch=d.config.channels[0],before=structuredClone(d);
 await page.goto('/admin/#channels');await page.getByLabel('管理员 Key',{exact:true}).fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();
 const row=page.locator('.channel-group').filter({hasText:ch.name});await row.getByRole('button',{name:'渠道设置',exact:true}).click();
 const editor=page.getByRole('dialog',{name:'渠道配置与凭据池',exact:true});await editor.getByRole('button',{name:'错误处理',exact:true}).click();
 await editor.getByRole('button',{name:'添加欠费识别规则',exact:true}).click();
 const modal=page.getByRole('dialog',{name:'新增欠费识别规则',exact:true});
 await modal.getByLabel('规则1名称',{exact:true}).fill('已确认欠费业务码');await modal.getByLabel('规则1状态',{exact:true}).fill('403');
 await modal.getByRole('button',{name:'暂存规则',exact:true}).click();await expect(modal.getByRole('alert')).toContainText('不能仅凭HTTP状态码确认欠费');
 await modal.getByLabel('规则1错误码',{exact:true}).fill('wallet_empty');
 await modal.getByLabel('规则1消息',{exact:true}).fill('^(?P<need>[0-9]+) wallet quota insufficient$');await modal.getByLabel('规则1匹配方式',{exact:true}).selectOption('regex');await modal.getByLabel('规则1正整数捕获组',{exact:true}).fill('need');
 await modal.getByLabel('规则1消息',{exact:true}).fill('');
 await expect(modal.getByLabel('规则1匹配方式',{exact:true})).toBeDisabled();await expect(modal.getByLabel('规则1忽略大小写',{exact:true})).toBeDisabled();await expect(modal.getByLabel('规则1正整数捕获组',{exact:true})).not.toBeVisible();
 for(const width of [1440,390]){await page.setViewportSize({width,height:844});expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(width);await modal.screenshot({path:info.outputPath(`quota-code-only-${width}.png`)});}
 await page.setViewportSize({width:1440,height:1000});await modal.getByRole('button',{name:'暂存规则',exact:true}).click();await expect(modal).not.toBeVisible();
 await expect(editor.locator('.quota-rule-card')).toContainText('消息：不匹配（按已配置的业务错误码识别）');
 await editor.getByRole('button',{name:'测试欠费识别',exact:true}).click();const sample=editor.getByLabel('欠费测试正文',{exact:true}),result=editor.getByLabel('欠费识别测试结果',{exact:true});
 async function check(body:string,matched:boolean){await sample.fill(body);await editor.getByRole('button',{name:'执行欠费识别测试',exact:true}).click();await expect(result).toContainText(matched?'已确认账户余额不足':'未确认欠费');}
 await check('{"error":{"code":"wallet_empty"}}',true);await check('{"error":{"code":"wallet_empty","message":"服务商已更改提示内容"}}',true);await check('{"error":{"code":"rate_limit_exceeded","message":"wallet quota insufficient"}}',false);
 await editor.getByLabel('欠费测试状态',{exact:true}).fill('429');await check('{"error":{"code":"wallet_empty"}}',false);await editor.getByLabel('欠费测试状态',{exact:true}).fill('403');
 expect(await live()).toEqual(before);
 await editor.getByRole('button',{name:'保存并生效',exact:true}).click();await expect(editor).not.toBeVisible();
 const saved=await live(),actual=saved.config.channels.find((c:any)=>c.id===ch.id);expect(actual.quota_rules).toHaveLength(1);expect(actual.quota_rules[0]).toMatchObject({message:'',codes:['wallet_empty'],statuses:[403],regex:true});expect(actual.quota_rules[0].positive_capture??'').toBe('');
 const {quota_rules:_,...originalFields}=ch,{quota_rules:__,...savedFields}=actual;expect(savedFields).toEqual(originalFields);
 await row.getByRole('button',{name:'渠道设置',exact:true}).click();await editor.getByRole('button',{name:'错误处理',exact:true}).click();await expect(editor.locator('.quota-rule-card')).toContainText('消息：不匹配');
 await editor.getByRole('button',{name:'编辑欠费规则 已确认欠费业务码',exact:true}).click();const edit=page.getByRole('dialog',{name:'编辑欠费识别规则',exact:true});
 await expect(edit.getByLabel('规则1消息',{exact:true})).toHaveValue('');await edit.getByLabel('规则1消息',{exact:true}).fill('wallet quota insufficient');await edit.getByLabel('规则1匹配方式',{exact:true}).selectOption('exact');await edit.getByRole('button',{name:'暂存规则',exact:true}).click();
 await editor.getByRole('button',{name:'测试欠费识别',exact:true}).click();await check('{"error":{"code":"wallet_empty","message":"different message"}}',false);await check('{"error":{"code":"wallet_empty","message":"wallet quota insufficient"}}',true);
 page.once('dialog',dialog=>dialog.accept());await editor.getByRole('button',{name:'取消',exact:true}).click();await expect(editor).not.toBeVisible();expect(await live()).toEqual(saved);
});
