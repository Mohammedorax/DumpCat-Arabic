const fs=require("fs"),z=require("zlib");
const files=["DumpCat.exe","DumpCat-Arabic.exe","LICENSE","NOTICE","THIRD_PARTY_NOTICES.md","README.ar.md"];
fs.writeFileSync("dist/resources.rsp",files.map(n=>{
 const src=fs.readFileSync((n.endsWith(".exe")?"dist/":"../")+n);
 fs.writeFileSync("dist/"+n+".gz",z.gzipSync(src,{level:9}));
 return "/resource:dist/"+n+".gz,"+n+".gz";
}).join("\n"))
