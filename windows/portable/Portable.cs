#if PORTABLE
using System;
using System.IO;
using System.Reflection;
using System.Windows.Forms;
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


 // A single visible, per-user Startup shortcut is shared by portable copies.
 // Its target is the GUI launcher. The installed edition has a separate setting.
 static string PortableStartupFolder=Environment.GetFolderPath(Environment.SpecialFolder.Startup);
 static string PortableLink {get{return Path.Combine(PortableStartupFolder,"DumpCat Portable.lnk");}}
 static string PortablePreference {get{return Path.Combine(Root,"startup.txt");}}
 static string PortableExe {get{return Path.Combine(PortableFolder,"DumpCat.exe");}}
 static NotifyIcon portableIcon;
 static ToolStripMenuItem portableStartup;
 static bool portableInitialized,portableTip;
 static bool SamePath(string a,string b){return String.Equals(a,b,StringComparison.OrdinalIgnoreCase);}

 static string StartupTarget(){
  if(!File.Exists(PortableLink))return "";
  dynamic shell=Activator.CreateInstance(Type.GetTypeFromProgID("WScript.Shell"));
  dynamic link=shell.CreateShortcut(PortableLink);
  if(link.Arguments!="--background"||!SamePath(Path.GetFileName((string)link.TargetPath),"DumpCat.exe"))
   throw new IOException("يوجد اختصار مختلف بالاسم نفسه في مجلد بدء التشغيل.");
  return (string)link.TargetPath;
 }
 static void SetPortableStartup(bool on){
  string target=StartupTarget();
  if(on){
   if(String.IsNullOrWhiteSpace(PortableStartupFolder))throw new IOException("مجلد بدء التشغيل غير متاح.");
   Directory.CreateDirectory(PortableStartupFolder);
   dynamic shell=Activator.CreateInstance(Type.GetTypeFromProgID("WScript.Shell"));
   dynamic link=shell.CreateShortcut(PortableLink);
   link.TargetPath=PortableExe;
   link.WorkingDirectory=PortableFolder;
   link.Arguments="--background";
   link.IconLocation=PortableExe+",0";
   link.Description="DumpCat Portable — تشغيل المهام المجدولة في الخلفية";
   link.Save();
   if(!SamePath(StartupTarget(),PortableExe))throw new IOException("لم يتم حفظ الاختصار.");
  }else if(SamePath(target,PortableExe))File.Delete(PortableLink);
  File.WriteAllText(PortablePreference,on?PortableExe:"off");
 }

 static void StartupNotice(string message){
  if(portableIcon!=null)portableIcon.ShowBalloonTip(5500,Name,message,ToolTipIcon.Info);
 }
 static void AttachPortableMenu(ContextMenuStrip menu,NotifyIcon icon){
  portableIcon=icon;
  portableStartup=new ToolStripMenuItem("التشغيل في الخلفية عند دخول ويندوز");
  Action refresh=delegate{
   try{portableStartup.Checked=SamePath(StartupTarget(),PortableExe);}
   catch(Exception e){portableStartup.Checked=false;Log("startup-read",e);}
  };
  refresh();
  menu.Opening+=delegate{refresh();};
  portableStartup.Click+=delegate{
   try{
    bool enable=!portableStartup.Checked;
    string old=StartupTarget();
    if(enable&&old!=""&&!SamePath(old,PortableExe)&&File.Exists(old)&&
       MessageBox.Show("توجد نسخة محمولة أخرى تعمل عند الدخول. هل تريد تشغيل هذه النسخة بدلًا منها؟",Name,MessageBoxButtons.YesNo)!=DialogResult.Yes)return;
    SetPortableStartup(enable);
   }catch(Exception ex){Log("startup-change",ex);Alert("تعذّر تغيير إعداد بدء التشغيل. تحقّق من صلاحيات المجلد.");}
   finally{refresh();}
  };
  menu.Items.Add(portableStartup);
 }
 static void FirstPortableWindow(){
  if(portableInitialized)return;
  portableInitialized=true;
  try{
   string saved=File.Exists(PortablePreference)?File.ReadAllText(PortablePreference):"";
   if(saved=="off"||SamePath(saved,PortableExe))return;
   string current=StartupTarget();
   if(current!=""&&!SamePath(current,PortableExe)&&File.Exists(current)){
    StartupNotice("توجد نسخة محمولة أخرى تبدأ عند الدخول. يمكنك تبديلها من قائمة الأيقونة.");
    return;
   }
   SetPortableStartup(true);
   portableStartup.Checked=true;
   StartupNotice("سيعمل البرنامج في الخلفية عند دخول ويندوز. يمكنك تعطيل ذلك من قائمة الأيقونة.");
  }catch(Exception e){
   Log("startup-enable",e);
   StartupNotice("تعذّر تفعيل التشغيل التلقائي. أعد المحاولة من قائمة الأيقونة.");
  }
 }
 static void PortableWindowClosed(object sender,FormClosedEventArgs e){
  if(!portableInitialized||portableTip||e.CloseReason!=CloseReason.UserClosing)return;
  portableTip=true;
  StartupNotice("أُغلقت النافذة فقط. تستمر المهام المجدولة. انقر مرتين على الأيقونة للعودة.");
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
