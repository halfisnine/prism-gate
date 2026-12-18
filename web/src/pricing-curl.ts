/** Parse browser cURL text as data. Never execute a shell, expand variables or read files. */
export type ImportedPricingCurl = {url:string;headers:Record<string,string>;ignored:string[]};
const maxCommandBytes=128*1024;
const encoder=new TextEncoder();
function fail(message:string):never{throw Error(message);}
function tokens(command:string):string[]{
 if(encoder.encode(command).length>maxCommandBytes)fail('cURL 超过 128 KiB，请只粘贴一次价格请求。');
 const cmd=/^\s*curl\.exe\b/i.test(command)||/\^\r?\n/.test(command)||/(?:^|\s)\^"/.test(command);
 if(cmd)command=command.replace(/\^\\\^"/g,'\\"').replace(/\^"/g,'"');
 const result:string[]=[];let word='',quote='',started=false;
 function push(){if(started){result.push(word);word='';started=false;}}
 for(let i=0;i<command.length;i++){
  const c=command[i],next=command[i+1];
  if(c==='\x00')fail('cURL 含无效字符。');
  if(!quote&&c==='#'&&!started){while(i<command.length&&command[i]!=='\n')i++;continue;}
  if(c==='\\'&&quote!=="'"||cmd&&c==='^'&&quote!=="'"){
   if(next==='\r'&&command[i+2]==='\n'){i+=2;continue;}
   if(next==='\n'){i++;continue;}
   if(next===undefined)fail('cURL 的转义不完整，请重新复制。');
   if(quote==='"'&&c==='\\'&&!['"','\\','$','`'].includes(next)){word+=c;started=true;continue;}
   word+=next;i++;started=true;continue;
  }
  if(quote){if(c===quote)quote='';else{if(quote==='"'&&(c==='$'||c==='`'))fail('请复制包含实际值的 cURL，不支持变量或命令替换。');word+=c;}started=true;continue;}
  if(c==='"'||c==="'"){quote=c;started=true;continue;}
  if(/\s/.test(c)){push();continue;}
  if(/[;&|<>`$]/.test(c))fail('请只粘贴一条完整的 cURL GET 命令；URL 和请求头请使用引号。');
  word+=c;started=true;
 }
 if(quote)fail('cURL 的引号不完整，请重新复制。');push();return result;
}
export function parsePricingCurl(command:string):ImportedPricingCurl{
 const args=tokens(command);if(!/^curl(?:\.exe)?$/i.test(args.shift()??''))fail('请粘贴以 curl 或 curl.exe 开头的命令。');
 let url='',method='GET';const headers:Record<string,string>=Object.create(null),ignored:string[]=[];
 const names=new Map<string,string>();
 const transport=new Set(['host','connection','content-length','transfer-encoding','accept-encoding']);
 function addURL(value:string){if(url)fail('一次只能导入一个价格请求地址。');url=value;}
 function header(name:string,value:string){
  name=name.trim();value=value.trim();const lower=name.toLowerCase();
  if(!/^[!#$%&'*+.^_`|~0-9a-z-]+$/i.test(name)||/[\r\n\0]/.test(value))fail('请求头名称或值格式无效。');
  if(transport.has(lower)||lower.startsWith('proxy-')){if(!ignored.includes(name))ignored.push(name);return;}
  if(names.has(lower))fail('存在重复的请求头名称，请保留每个名称的一项。');
  if(lower==='user-agent'&&!value)fail('User-Agent 不能为空。');
  names.set(lower,name);headers[name]=value;
 }
 for(let i=0;i<args.length;i++){
  const arg=args[i];let option=arg,attached:string|undefined;
  if(arg.startsWith('--')&&arg.includes('=')){const index=arg.indexOf('=');option=arg.slice(0,index);attached=arg.slice(index+1);}
  else if(/^-[HbAeX].+/.test(arg)){option=arg.slice(0,2);attached=arg.slice(2);}
  function value(){if(attached!==undefined)return attached;if(i+1>=args.length)fail('cURL 选项缺少参数。');return args[++i];}
  if(option==='--url'){addURL(value());continue;}
  if(option==='-X'||option==='--request'){method=value().toUpperCase();if(method!=='GET')fail('在线价格来源仅支持 GET 请求。');continue;}
  if(option==='-H'||option==='--header'){
   const text=value();if(text.startsWith('@'))fail('不支持从文件读取请求头，请粘贴实际请求头。');
   const colon=text.indexOf(':');if(colon<=0)fail('请求头需要使用「名称: 值」格式。');header(text.slice(0,colon),text.slice(colon+1));continue;
  }
  if(option==='-b'||option==='--cookie'){const text=value();if(text&&!text.includes('=')||text.startsWith('@'))fail('请复制实际 Cookie 值，不支持 Cookie 文件。');header('Cookie',text);continue;}
  if(option==='-A'||option==='--user-agent'){header('User-Agent',value());continue;}
  if(option==='-e'||option==='--referer'){header('Referer',value());continue;}
  if(['--compressed','--globoff','-g','--silent','-s','--show-error','-S','--fail','-f','--http2'].includes(option))continue;
  if(option.startsWith('-'))fail('包含不支持的 cURL 选项，请使用浏览器复制的单个 GET 请求。');
  addURL(arg);
 }
 validatePricingCurlURL(url);
 if(names.size>32||encoder.encode(Object.entries(headers).map(([k,v])=>k+v).join('')).length>16384)fail('请求头超过限制：最多32项、合计16 KiB。');
 return {url,headers,ignored};
}
export function validatePricingCurlURL(value:string){
 let u:URL;try{u=new URL(value);}catch{fail('未找到有效的完整价格 URL。');}
 if(value.length>2048||!['http:','https:'].includes(u.protocol)||u.username||u.password||u.hash||/\s/.test(value))fail('价格 URL 需使用 http/https，且不能包含账号、密码或片段。');
}
const shellQuote=(value:string)=>"'"+value.replace(/'/g,"'\\''")+"'";
export function pricingCurlText(url:string,headers:Record<string,string>):string{
 validatePricingCurlURL(url);
 return ['curl --globoff --request GET --url '+shellQuote(url),...Object.entries(headers).map(([name,value])=>'  --header '+shellQuote(`${name}: ${value}`))].join(' \\\n');
}
