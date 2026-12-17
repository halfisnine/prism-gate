self.onmessage=(event:MessageEvent<{names:string[];query:string}>)=>{
 try{const regex=new RegExp(event.data.query,'i');self.postMessage({names:event.data.names.filter(name=>regex.test(name))});}
 catch{self.postMessage({error:'正则表达式无效，请检查后重试。'});}
};
export {};
