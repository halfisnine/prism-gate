import {test,expect} from '@playwright/test';
import {parsePricingCurl,pricingCurlText} from '../src/pricing-curl';

test('浏览器Bash cURL解析URL、Cookie、Bearer、UA、引用和注释',()=>{
 const parsed=parsePricingCurl(String.raw`curl --url 'https://supplier.test/api/v1/model-plaza?timezone=Asia%2FShanghai' \
 -H 'accept: application/json, text/plain, */*' \
 -H 'authorization: Bearer fake-browser-token' \
 -b 'session=fake-cookie; second=a=b' \
 # -H 'cache-control: ignored'
 -H 'new-api-user: 123' \
 -A 'Fake Chrome/158' -e 'https://supplier.test/model-plaza?embedded=1' --compressed`);
 expect(parsed.url).toBe('https://supplier.test/api/v1/model-plaza?timezone=Asia%2FShanghai');
 expect(parsed.headers).toEqual({accept:'application/json, text/plain, */*',authorization:'Bearer fake-browser-token',Cookie:'session=fake-cookie; second=a=b','new-api-user':'123','User-Agent':'Fake Chrome/158',Referer:'https://supplier.test/model-plaza?embedded=1'});
});

test('常见Windows CMD续行和内嵌引号',()=>{
 const parsed=parsePricingCurl(String.raw`curl.exe ^"https://supplier.test/api/pricing^" ^
 -H ^"sec-ch-ua: ^\^"Chromium^\^";v=^\^"158^\^"^" ^
 --cookie ^"session=fake^"`);
 expect(parsed.headers['sec-ch-ua']).toBe('"Chromium";v="158"');expect(parsed.headers.Cookie).toBe('session=fake');
});

test('传输专用头跳过，等号选项及短选项附值',()=>{
 const result=parsePricingCurl(`curl --url='https://supplier.test/api/pricing' -XGET -H'X-Test: a:b' --header='Host: supplier.test' -H 'Accept-Encoding: gzip, br' -b'session=fake'`);
 expect(result.headers).toEqual({'X-Test':'a:b',Cookie:'session=fake'});expect(result.ignored).toEqual(['Host','Accept-Encoding']);
});

test('导出cURL能准确往返单引号、反斜杠、美元、命令样式字面文本和Unicode',()=>{
 const headers={'Cookie':"session=it's-fake",'X-Note':String.raw`literal $(no-command) \\ "quoted" 中文`};
 const text=pricingCurlText('https://supplier.test/api/pricing?group=a&x=b',headers);
 expect(parsePricingCurl(text)).toEqual({url:'https://supplier.test/api/pricing?group=a&x=b',headers,ignored:[]});
});

for(const [name,text] of Object.entries({
 '非GET':`curl 'https://supplier.test/api/pricing' -X POST`,
 '请求体':`curl 'https://supplier.test/api/pricing' --data 'private=fake'`,
 '多个地址':`curl 'https://supplier.test/a' 'https://supplier.test/b'`,
 '命令链':`curl 'https://supplier.test/a'; echo fake`,
 '变量':`curl "$URL"`,
 '重定向':`curl -L 'https://supplier.test/a'`,
 '头文件':`curl 'https://supplier.test/a' -H @headers.txt`,
 'Cookie文件':`curl 'https://supplier.test/a' -b cookies.txt`,
 '重复头':`curl 'https://supplier.test/a' -H 'Cookie: a=1' -H 'cookie: b=2'`,
 '引号':`curl 'https://supplier.test/a`,
 '头换行':"curl 'https://supplier.test/a' -H 'X-Fake: fake\nvalue'",
 'URL认证':`curl 'https://name:fake-password@supplier.test/a'`,
 '超限':`curl 'https://supplier.test/a' -H 'Cookie: session=${'a'.repeat(17000)}'`,
})){test(`拒绝${name}且错误不回显凭据`,()=>{expect(()=>parsePricingCurl(text)).toThrow();try{parsePricingCurl(text);}catch(e){expect(String(e)).not.toContain('fake-password');}});}


test('合法请求头名不会因JavaScript对象原型属性而丢失',()=>{
 const parsed=parsePricingCurl("curl 'https://supplier.test/api/pricing' -H '__proto__: literal-value' -H 'constructor: literal-constructor'");
 expect(Object.keys(parsed.headers)).toEqual(['__proto__','constructor']);expect(parsed.headers['__proto__']).toBe('literal-value');
 expect(parsePricingCurl(pricingCurlText(parsed.url,parsed.headers)).headers).toEqual(parsed.headers);
});


test('导出固定关闭cURL自身URL展开，括号查询保持单个字面地址',()=>{
 const url='https://supplier.test/api/pricing?group={a,b}&filter[model]=native';
 const exported=pricingCurlText(url,{});expect(exported).toContain('curl --globoff ');expect(parsePricingCurl(exported).url).toBe(url);
});
