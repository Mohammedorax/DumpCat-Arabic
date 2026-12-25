const http=require('node:http'),fs=require('node:fs'),path=require('node:path');
process.chdir(path.join(__dirname,'..'));
const assets=new Map();
for(const base of ['web/assets','site/demo/assets']){
 for(const f of fs.readdirSync(base,{recursive:true})){
 const k=f.replaceAll('\\','/');
 if(!/\.(js|svg|css)$/.test(k)||base.startsWith('site')&&!/^js\/(api|demo-.*)\.js$/.test(k))continue;
 assets.set('/assets/'+k,fs.readFileSync(base+'/'+f,'utf8').replaceAll('/demo/assets/','/assets/'));
 }}
assets.set('/',fs.readFileSync('web/index.html','utf8').replace('</body>','<script type="module" src="/preview.js"></script></body>').replace('</head>',`<style>body{padding-bottom:30px}#preview{position:fixed;bottom:0;left:0;right:0;background:#783800;color:white;font:600 14px/30px "Segoe UI",sans-serif;text-align:center;z-index:9999}</style></head>`));
assets.set('/preview.js',`import {language} from '/assets/js/locale.js';
const ar=language==='ar',bar=document.createElement('div');
bar.id='preview';bar.textContent=ar?'معاينة محلية ببيانات تجريبية • لا تُدخل بيانات اتصال حقيقية':'Local demo • Sample data only • Do not enter credentials';
document.body.append(bar);
document.addEventListener('click',e=>{if(e.target.closest('a[href^="/api/"]')){e.preventDefault();alert(ar?'لا توجد ملفات حقيقية في المعاينة':'No actual files in preview.')}},true);`);
http.createServer((req,res)=>{
 const key=req.url.split('?')[0];
 if(!assets.has(key)||req.headers.host!=='127.0.0.1:18479'){res.writeHead(404);res.end();return}
 res.writeHead(200,{'Content-Type':({'js':'text/javascript','css':'text/css','svg':'image/svg+xml'}[key.split('.').pop()]||'text/html')+'; charset=utf-8','Cache-Control':'no-store','Content-Security-Policy':"default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; connect-src 'none'; form-action 'none'; frame-ancestors 'none'"});res.end(assets.get(key));
}).listen(18479,'127.0.0.1',()=>console.log('http://127.0.0.1:18479/'));
