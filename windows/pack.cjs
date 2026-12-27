const fs=require("fs"),z=require("zlib");
const files=["Microsoft.Web.WebView2.Core.dll","Microsoft.Web.WebView2.WinForms.dll","WebView2Loader.dll","DumpCat.exe","DumpCat-Arabic.exe","syncthing.exe","syncthing-notices.txt","7za.exe","7zip-license.txt","LICENSE","NOTICE","THIRD_PARTY_NOTICES.md","README.ar.md"];
fs.writeFileSync("dist/resources.rsp",files.map(n=>{
 const src=fs.readFileSync((n==="syncthing-notices.txt"||n==="7zip-license.txt"||/\.(exe|dll)$/.test(n)?"dist/":"../")+n);
 fs.writeFileSync("dist/"+n+".gz",z.gzipSync(src,{level:9}));
 return "/resource:dist/"+n+".gz,"+n+".gz";
}).join("\n"))
