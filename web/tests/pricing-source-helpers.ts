import type {Locator} from '@playwright/test';
export async function quoteSources(modal:Locator,name:string){
 const outer=modal.locator('.batch-group-container');
 if(!await outer.evaluate(el=>(el as HTMLDetailsElement).open))await outer.locator(':scope > summary').click();
 const group=outer.locator('.batch-model-groups > details').filter({has:modal.page().locator(':scope > summary').filter({hasText:name})});
 if(!await group.evaluate(el=>(el as HTMLDetailsElement).open))await group.locator(':scope > summary').click();
 return group;
}
