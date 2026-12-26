#if PORTABLE
using System;
using System.IO;
using System.Reflection;
using System.Security.Cryptography;
using System.Security.Principal;
using System.Security.AccessControl;
using System.Text;
using Microsoft.Web.WebView2.Core;

static partial class Desktop {
 static string PortableFolder {get{return Path.GetDirectoryName(Assembly.GetExecutingAssembly().Location);}}
 static string PortableRuntime;
 static string PortableSignal(){
  using(var sha=SHA256.Create()){
   string identity=WindowsIdentity.GetCurrent().User.Value+"|"+PortableFolder.ToUpperInvariant();
   return @"Local\DumpCatPortable-"+BitConverter.ToString(sha.ComputeHash(Encoding.UTF8.GetBytes(identity))).Replace("-","");
  }
 }

 // Fixed WebView2 >=120 needs AppContainer read/execute on Windows 10.
 // Never change the ACL on the profile, backups or the parent directory.
 static void AllowRuntimeRead(string folder){
  var info=new DirectoryInfo(folder);
  if((info.Attributes & FileAttributes.ReparsePoint)!=0)throw new IOException("استخدم مجلد مشغّل محليًا دون روابط.");
  var acl=info.GetAccessControl();
  bool changed=false;
  var flags=InheritanceFlags.ContainerInherit|InheritanceFlags.ObjectInherit;
  foreach(var id in new[]{"S-1-15-2-1","S-1-15-2-2"}){
   var sid=new SecurityIdentifier(id);
   bool allowed=false;
   foreach(FileSystemAccessRule rule in acl.GetAccessRules(true,true,typeof(SecurityIdentifier))){
    if(sid.Equals(rule.IdentityReference)&&rule.AccessControlType==AccessControlType.Allow&&
       (rule.FileSystemRights&FileSystemRights.ReadAndExecute)==FileSystemRights.ReadAndExecute&&
       (rule.InheritanceFlags&flags)==flags){allowed=true;break;}
   }
   if(!allowed){
    acl.AddAccessRule(new FileSystemAccessRule(sid,FileSystemRights.ReadAndExecute,flags,PropagationFlags.None,AccessControlType.Allow));
    changed=true;
   }
  }
  if(changed)info.SetAccessControl(acl);
 }

 static void PreparePortable(){
  if(!File.Exists(Path.Combine(Bin,"DumpCat-Arabic.exe")))
   throw new IOException("فك ضغط جميع الملفات في مجلد واحد ثم شغّل DumpCat.exe من المجلد المستخرج.");
  if(new Uri(PortableFolder).IsUnc||new DriveInfo(Path.GetPathRoot(PortableFolder)).DriveType==DriveType.Network)
   throw new IOException("استخرج النسخة المحمولة في مجلد محلي خاص بك.");
  try{
   Directory.CreateDirectory(Root);
   using(new FileStream(Path.Combine(Root,Guid.NewGuid().ToString("N")+".tmp"),FileMode.CreateNew,FileAccess.Write,FileShare.None,1,FileOptions.DeleteOnClose)){}
  }catch(Exception){throw new IOException("تعذّرت الكتابة في مجلد Profile. انقل النسخة المحمولة إلى مجلد خاص بك يسمح بالكتابة.");}
  string fixedDir=Path.Combine(PortableFolder,"WebView2");
  if(File.Exists(Path.Combine(fixedDir,"msedgewebview2.exe"))){
   PortableRuntime=fixedDir;
   var version=Environment.OSVersion.Version;
   if(version.Major==10 && version.Build<22000)AllowRuntimeRead(fixedDir);
  }
  try{
   if(String.IsNullOrEmpty(CoreWebView2Environment.GetAvailableBrowserVersionString(PortableRuntime)))throw new IOException();
  }catch(Exception){
   throw new IOException("مشغّل WebView2 غير متاح. نزّل النسخة المحمولة الكاملة وفك جميع ملفاتها في مجلد محلي ثم افتح DumpCat.exe.");
  }
 }
}
#endif
