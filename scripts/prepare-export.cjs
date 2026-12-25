const fs=require('fs'),p='internal/config/config.go';
const dir=fs.mkdtempSync(require('path').join(require('os').tmpdir(),'DumpCatPackage-'));
for(const item of ['go.mod','go.sum','LICENSE','NOTICE','VERSION','cmd','internal','web']) fs.cpSync(item,dir+'/'+item,{recursive:true});
const file=dir+'/'+p;
const original=fs.readFileSync(file,'utf8');
if(!original.includes('Listen: ":6369"'))throw Error('Unexpected config');
fs.writeFileSync(file,original.replace('Listen: ":6369"','Listen: "127.0.0.1:6369"'));
console.log(dir);
