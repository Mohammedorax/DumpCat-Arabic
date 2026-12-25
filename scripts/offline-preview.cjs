const fs = require('fs'),path=require('path').posix;
const server=fs.readFileSync(__dirname+'/preview-ar.cjs','utf8').split('http.createServer')[0];
const assets=require('vm').runInNewContext(server+'\nassets',{require,__dirname,process});
const imports={},logo='data:image/svg+xml;base64,'+Buffer.from(assets.get('/assets/favicon.svg')).toString('base64');
const key=k=>'dumpcat'+k;
for(const [file,code] of assets){
 if(!file.endsWith('.js'))continue;
 let source=code.replaceAll('/assets/favicon.svg',logo).replace(/(from\s*|import\s*)['"]([./][^'"]+\.js)['"]/g,(_,prefix,rel)=>{
 const dest=path.resolve(path.dirname(file),rel);if(!assets.has(dest))throw Error(dest);
 return prefix+JSON.stringify(key(dest));
 }).replace('import(`./pages/','import(`dumpcat/assets/js/pages/');
 imports[key(file)]='data:text/javascript;base64,'+Buffer.from(source).toString('base64');
}
const html=assets.get('/').replace('/assets/favicon.svg',logo)
.replace('<link rel="stylesheet" href="/assets/app.css">',()=>'<style>'+assets.get('/assets/app.css')+'</style>')
.replace('<script src="/assets/js/theme.js"></script>',()=>'<script>'+assets.get('/assets/js/theme.js')+'</script><script type="importmap">'+JSON.stringify({imports})+'</script>')
.replace(/<script type="module" src="([^"]+)"><\/script>/g,(_,file)=>'<script type="module">import "'+key(file)+'";</script>')
.replace('<head>',`<head><meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'unsafe-inline' data:; style-src 'unsafe-inline'; img-src data: blob:; form-action 'none'">`);
fs.writeFileSync('DumpCat-Preview.html',html);
console.log(Object.keys(imports).length,html.length);
