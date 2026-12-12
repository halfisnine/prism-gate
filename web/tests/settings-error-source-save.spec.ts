import {test, expect, type APIRequestContext} from './isolated-service';
const admin='foundation-test-admin-'+'a'.repeat(32), headers={Authorization:`Bearer ${admin}`};
async function live(r:APIRequestContext){return(await(await r.get('/api/admin/live/draft',{headers})).json()).data;}
async function write(r:APIRequestContext,path:string,data:unknown,method='POST'){
 const response=await r.fetch('/api/admin/live/'+path,{headers,method,data});expect(response.status(),await response.text()).toBe(200);return(await response.json()).data;
}
for(const mode of ['import','remote'])test(`系统设置保存错误规则保留${mode}价格来源、快照及渠道其他配置`,async({page,request},info)=>{
 let d=await live(request);
 d=await write(request,'channels',{draft_revision:d.revision,name:`settings-source-${mode}`,adapter:'newapi',base_url:'https://gateway.example.test',enabled:true,protocols:['openai_chat'],header_set:{'X-Custom':'preserve'},header_remove:['X-Remove'],timeouts:{connect_seconds:13},attempt_policy:{mode:'all'},error_rules:[],ip_rewrite:{enabled:true,headers:['X-Forwarded-For'],addresses:['192.0.2.41'],rebind_keys:[]}});
 const id=d.config.channels[0].id;
 await write(request,'keys/import',{draft_revision:d.revision,channel_id:id,format:'single',content:'settings-source-fixture-key'});
 d=await live(request);
 d=await write(request,`channels/${id}/pricing-source`,{draft_revision:d.revision,source:{mode,url:mode==='remote'?'https://prices.example.test/pricing':'',group:'default',units_per_cny:'20',display_multiplier:'1.25'},headers:{'X-Source-Test':'fixture-header-preserved'}},'PUT');
 await write(request,`channels/${id}/pricing-snapshots`,{draft_revision:d.revision,content:JSON.stringify({success:true,group_ratio:{default:1},data:[{model_name:'source-test-model',quota_type:1,model_price:2,enable_groups:['default']}]})});
 const snapshot=async()=>(await(await request.get(`/api/admin/live/channels/${id}/pricing-snapshots`,{headers})).json()).data;
 const before=await live(request),beforeSnapshot=await snapshot(),original=before.config.channels[0];expect(original.pricing_source.secret_ref).toBeTruthy();expect(Object.keys(original.ip_rewrite.bindings)).toHaveLength(1);
 await page.goto('/admin/#settings');await page.getByLabel('管理员 Key',{exact:true}).fill(admin);await page.getByRole('button',{name:'登录',exact:true}).click();await page.getByRole('button',{name:'错误处理',exact:true}).click();await page.getByLabel('错误处理配置范围',{exact:true}).selectOption(id);
 await page.getByRole('button',{name:'添加欠费识别规则',exact:true}).click();const modal=page.getByRole('dialog',{name:'新增欠费识别规则',exact:true});
 await modal.getByLabel('规则8名称',{exact:true}).fill('可靠业务码');await modal.getByLabel('规则8错误码',{exact:true}).fill('wallet_empty');await modal.getByRole('button',{name:'暂存规则',exact:true}).click();await expect(modal).not.toBeVisible();
 async function save(){const pending=page.waitForResponse(r=>r.url().endsWith(`/channels/${id}`)&&r.request().method()==='PATCH');await page.getByRole('button',{name:'保存并生效',exact:true}).click();const response=await pending;expect(response.status(),await response.text()).toBe(200);const body=response.request().postDataJSON();expect(Object.keys(body).sort()).toEqual(['draft_revision','name','adapter','base_url','enabled','protocols','attempt_policy','timeouts','error_rules','quota_rules','quota_error_response'].filter(k=>body[k]!==undefined).sort());await expect(page.locator('.settings-save-bar')).toContainText('已保存');}
 await save();
 let saved=await live(request);expect(saved.config.channels[0].quota_rules).toHaveLength(8);expect(saved.config.channels[0].quota_rules[7]).toMatchObject({codes:['wallet_empty'],message:''});
 const {quota_rules:_q,...rest}=saved.config.channels[0],{quota_rules:_o,...originalRest}=original;expect(rest).toEqual(originalRest);expect(saved.config.keys).toEqual(before.config.keys);expect(saved.config.models).toEqual(before.config.models);expect(await snapshot()).toEqual(beforeSnapshot);
 await page.reload();await page.getByRole('button',{name:'错误处理',exact:true}).click();await page.getByLabel('错误处理配置范围',{exact:true}).selectOption(id);await expect(page.locator('.quota-rule-card')).toHaveCount(8);await expect(page.locator('.quota-rule-card').last()).toContainText('消息：不匹配');
 await page.getByRole('tab',{name:'最终错误消息',exact:true}).click();await page.getByLabel('渠道欠费响应方式',{exact:true}).selectOption('custom');await page.getByLabel('渠道欠费消息',{exact:true}).fill('请联系管理员补充余额');await page.getByRole('button',{name:'新增规则',exact:true}).click();const message=page.getByRole('dialog',{name:'新增最终错误消息规则',exact:true});await message.getByLabel('规则名称',{exact:true}).fill('服务商参数错误');await message.getByLabel('规则原始状态',{exact:true}).fill('422');await message.getByLabel('规则返回消息',{exact:true}).fill('请检查参数');await message.getByRole('button',{name:'暂存规则',exact:true}).click();
 await save();saved=await live(request);
 expect(saved.config.channels[0].quota_rules).toHaveLength(8);expect(saved.config.channels[0].quota_error_response).toEqual({enabled:true,message:'请联系管理员补充余额'});expect(saved.config.channels[0].error_rules[0].match.statuses).toEqual([422]);
 const {quota_rules:_a,error_rules:_b,quota_error_response:_c,...unchanged}=saved.config.channels[0],{quota_rules:_d,error_rules:_e,quota_error_response:_f,...expected}=original;expect(unchanged).toEqual(expected);expect(saved.config.keys).toEqual(before.config.keys);expect(await snapshot()).toEqual(beforeSnapshot);
 await page.reload();await page.getByRole('button',{name:'错误处理',exact:true}).click();await page.getByLabel('错误处理配置范围',{exact:true}).selectOption(id);await page.getByRole('tab',{name:'最终错误消息',exact:true}).click();await expect(page.getByLabel('渠道欠费消息',{exact:true})).toHaveValue('请联系管理员补充余额');await expect(page.locator('.error-rule-row')).toContainText('服务商参数错误');await page.screenshot({path:info.outputPath(`settings-source-${mode}.png`)});
});
