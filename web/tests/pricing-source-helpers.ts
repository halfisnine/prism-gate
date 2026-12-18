import type {Locator} from '@playwright/test';
export async function quoteSources(modal:Locator,name:string){
 const outer=modal.locator('.batch-group-container');
 if(!await outer.evaluate(el=>(el as HTMLDetailsElement).open))await outer.locator(':scope > summary').click();
 const group=outer.locator('.batch-model-groups > details').filter({has:modal.page().locator(':scope > summary').filter({hasText:name})});
 if(!await group.evaluate(el=>(el as HTMLDetailsElement).open))await group.locator(':scope > summary').click();
 return group;
}

export async function applyCandidateNameRule(modal:Locator){
 const find=modal.getByLabel('批量查找文本',{exact:true});if(await find.count()&&await find.inputValue())await modal.getByRole('button',{name:'应用文本替换',exact:true}).click();
}
export async function addFromPriceCatalog(modal:Locator){
 await modal.getByRole('button',{name:'从价格目录添加',exact:true}).click();const dialog=modal.page().getByRole('dialog',{name:'价格目录模型选择',exact:true});
 await dialog.getByLabel('当前渠道映射筛选',{exact:true}).selectOption('all');await dialog.getByRole('button',{name:'全选',exact:true}).click();await dialog.getByRole('button',{name:'将所选加入批量列表',exact:true}).click();await applyCandidateNameRule(modal);
}

// These pricing scenarios intentionally retain original names; acknowledge the
// separate naming review before checking their original pricing assertions.
export async function saveMapping(modal:Locator){
 await modal.getByRole('button',{name:'保存并生效',exact:true}).click();
 const review=modal.page().getByRole('dialog',{name:'核对对外名称',exact:true});
 if(await review.count())await review.getByRole('button',{name:'确认保留原名并保存',exact:true}).click();
}
