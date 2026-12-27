using System;
using System.IO;
using System.Diagnostics;
using System.Linq;
using System.Net;
using System.Text;
using System.Windows.Forms;
using System.Collections.Generic;
using System.Security.Cryptography;
using System.IO.Compression;
using System.Web.Script.Serialization;

static partial class Desktop {
 const string RollbackTools="rollback-tools.txt";
 static readonly string[] PortableHelpers={"syncthing.exe","7za.exe"};
 static string HelperInventory(string engine){
  return "v1:"+String.Join(",",PortableHelpers.Where(tool=>File.Exists(Path.Combine(engine,tool))));
 }
 static readonly string[] Files={"DumpCat.exe","PortableUpdate.exe","Engine","Microsoft.Web.WebView2.Core.dll","Microsoft.Web.WebView2.WinForms.dll","WebView2Loader.dll","LICENSE","NOTICE","THIRD_PARTY_NOTICES.md","README.ar.txt"};
 static void CheckPackage(string folder,bool full,bool previousVersion=false){
  foreach(string name in Files){
   string path=Path.Combine(folder,name);
   if(name=="Engine"){
    if(previousVersion){
     // Older snapshots have no inventory. New snapshots must still contain
     // precisely the helpers that were present when the update began.
     string inventory=null;
     try{inventory=File.ReadAllText(Path.Combine(folder,RollbackTools));}
     catch(FileNotFoundException){}
     if(inventory!=null&&inventory!=HelperInventory(path))throw new InvalidDataException(RollbackTools);
    }
    foreach(string tool in PortableHelpers){
     string exe=Path.Combine(path,tool);
     // Rollback only. Portable 2.4 predates transport and 2.5 predates 7-Zip.
     if(previousVersion && !File.Exists(exe))continue;
     if(!File.Exists(exe)||new FileInfo(exe).Length==0)throw new InvalidDataException(tool);
    }
    path=Path.Combine(path,"DumpCat-Arabic.exe");
   }
   if(!File.Exists(path)||new FileInfo(path).Length==0)throw new InvalidDataException(name);
  }
  string runtime=Path.Combine(folder,@"WebView2\msedgewebview2.exe");
  if(Directory.Exists(Path.Combine(folder,"WebView2"))!=full||File.Exists(runtime)!=full||(full&&new FileInfo(runtime).Length==0))throw new InvalidDataException("msedgewebview2.exe");
  if(Directory.Exists(Path.Combine(folder,"Profile")))throw new InvalidDataException();
 }
#if UPDATER
 static void MovePart(string from,string to){
  // Windows can briefly retain handles after the engine stops. Retry only
  // the affected rename, including during undo, without replaying the swap.
  for(int attempt=0;;attempt++){
   try{
    var attributes=File.GetAttributes(from);
    if((attributes&FileAttributes.ReparsePoint)!=0)throw new InvalidDataException("Unexpected link");
    if((attributes&FileAttributes.Directory)!=0)Directory.Move(from,to);else File.Move(from,to);
    return;
   }catch(Exception e){
    int code=e.HResult;
    if(attempt>=20 || !(e is IOException || e is UnauthorizedAccessException) ||
       (code!=unchecked((int)0x80070005) && code!=unchecked((int)0x80070020) && code!=unchecked((int)0x80070021)))throw;
    System.Threading.Thread.Sleep(250);
   }
  }
 }
 // All moves are on the same volume. Only named payload components change.
 static void Swap(string app,string incoming,string previous){
  bool full=File.Exists(Path.Combine(app,@"WebView2\msedgewebview2.exe"));
  CheckPackage(incoming,full,incoming==previous);
  var undo=new Stack<Action>();
  Action<string,string> move=(a,b)=>{MovePart(a,b);undo.Push(()=>MovePart(b,a));};
  string old=previous+"-"+Guid.NewGuid().ToString("N");
  Directory.CreateDirectory(old);
  File.WriteAllText(Path.Combine(old,RollbackTools),HelperInventory(Path.Combine(app,"Engine")));
  try{
   foreach(string name in (full?Files.Concat(new[]{"WebView2"}):Files)){
    string part=Path.Combine(app,name);
    move(part,Path.Combine(old,name));
    move(Path.Combine(incoming,name),part);
   }
   if(Directory.Exists(previous))move(previous,old+".older");
   move(old,previous);
  }catch(Exception failure){
   // A locked file must not prevent independent parts from being restored.
   var errors=new List<Exception>{failure};
   while(undo.Count!=0){
    try{undo.Pop()();}catch(Exception e){errors.Add(e);}
   }
   // Never retry a swap against a partially restored directory.
   if(errors.Count>1)throw new AggregateException("Incomplete portable rollback",errors);
   throw;
  }
 }
 [STAThread] static int Main(string[] args){
  if(args.Length!=2||!(args[1]=="open"||args[1]=="silent"))return 2;
  var work=new DirectoryInfo(AppDomain.CurrentDomain.BaseDirectory);
  if(!work.Name.StartsWith("swap-")||work.Parent.Name!="Profile")return 3;
  string app=work.Parent.Parent.FullName,previous=Path.Combine(work.Parent.FullName,"Previous");
  string incoming=Path.Combine(work.FullName,"payload");
  bool rollback=File.Exists(Path.Combine(work.FullName,"rollback"));
  int result=0;
  try{
   try{using(var parent=Process.GetProcessById(int.Parse(args[0]))){if(!parent.WaitForExit(45000))return 4;}}catch(ArgumentException){}
   Swap(app,rollback?previous:incoming,previous);
  }catch(Exception e){
   File.AppendAllText(Path.Combine(work.Parent.FullName,"desktop.log"),DateTime.Now+" update "+e+Environment.NewLine);
   if(e is AggregateException){
    MessageBox.Show("لم تكتمل استعادة ملفات البرنامج. أوقفنا التشغيل لتجنب خلط الإصدارات. احتفظ بمجلد Profile وراجع سجل التشخيص.","OraxBAK");
    return 6;
   }
   result=5;
   MessageBox.Show("تعذّر إتمام التحديث. راجع سجل التشخيص في مجلد Profile.","DumpCat");
  }
  Process.Start(new ProcessStartInfo(Path.Combine(app,"DumpCat.exe"),args[1]=="silent"?"--background":""){WorkingDirectory=app,UseShellExecute=false});
  return result;
 }
#else
 static string PendingUpdate;
 static string PreviousPortable {get{return Path.Combine(Root,"Previous");}}
 static string AutoFile {get{return Path.Combine(Root,"portable-auto.on");}}
 static void StageZip(string zip,string digest,string work,bool full){
  using(var input=File.OpenRead(zip))
  using(var hash=SHA256.Create()){
   string actual="sha256:"+BitConverter.ToString(hash.ComputeHash(input)).Replace("-","").ToLowerInvariant();
   if(!String.Equals(actual,digest,StringComparison.Ordinal))throw new InvalidDataException("SHA-256");
   input.Position=0;
   using(var archive=new ZipArchive(input,ZipArchiveMode.Read)){
    long bytes=0;
    foreach(var e in archive.Entries){
     bytes=checked(bytes+e.Length);
     if(bytes>2200000000L||e.FullName.Contains(":")||e.FullName.Split('/','\\').Contains(".."))throw new InvalidDataException();
    }
    string extract=Path.Combine(work,"unpack");
    archive.ExtractToDirectory(extract);
    string folder=Directory.GetDirectories(extract).Single();
    CheckPackage(folder,full);
    Directory.Move(folder,Path.Combine(work,"payload"));
   }
  }
 }
 static void ApplyUpdate(){
  var file=Path.Combine(PendingUpdate,"PortableUpdate.exe");
  Process.Start(new ProcessStartInfo(file,Process.GetCurrentProcess().Id+" "+((window==null||window.IsDisposed)?"silent":"open")){WorkingDirectory=PendingUpdate,UseShellExecute=false});
 }
 static void QueueUpdate(string work,Process engine){
  if(PendingImport!=null||PendingUpdate!=null||engine.HasExited)throw new IOException();
  File.Copy(Path.Combine(PortableFolder,"PortableUpdate.exe"),Path.Combine(work,"PortableUpdate.exe"));
  PendingUpdate=work;
  using(var stop=System.Threading.EventWaitHandle.OpenExisting(Signal+"-update"))stop.Set();
 }
 static async void GetPortableUpdate(bool manual,Process engine){
  if(updating||PendingUpdate!=null||PendingImport!=null||(!manual&&File.Exists(PinFile)))return;
  updating=true;
  string work=Path.Combine(Root,"swap-"+Guid.NewGuid().ToString("N"));
  try{
   ServicePointManager.SecurityProtocol|=SecurityProtocolType.Tls12;
   const string repo="Mohammedorax/OraxBAK";
   using(var client=new WebClient()){
    client.Headers[HttpRequestHeader.UserAgent]="DumpCat-Portable";
    client.Encoding=Encoding.UTF8;
    var json=await client.DownloadStringTaskAsync(new Uri("https://api.github.com/repos/"+repo+"/releases/latest"));
    dynamic release=new JavaScriptSerializer().DeserializeObject(json);
    string tag=release["tag_name"];
    System.Version latest;
    if(!tag.StartsWith("v")||!System.Version.TryParse(tag.Substring(1),out latest)||"v"+latest!=tag)throw new InvalidDataException();
    if(latest<=new System.Version(Version)){if(manual)Alert("أنت تستخدم أحدث إصدار.");return;}
    bool full=PortableRuntime!=null;
    string asset=full?"DumpCat-Portable.zip":"DumpCat-Portable-Lite.zip";
    foreach(dynamic entry in release["assets"]){
     if(entry["name"]!=asset)continue;
     string digest=entry["digest"];
     if(String.IsNullOrEmpty(digest)||!digest.StartsWith("sha256:"))throw new InvalidDataException();
     if(manual&&MessageBox.Show("تحديث النسخة المحمولة إلى "+tag+" وإعادة تشغيل البرنامج؟",Name,MessageBoxButtons.YesNo)!=DialogResult.Yes)return;
     Directory.CreateDirectory(work);
     string zip=Path.Combine(work,"update.zip");
     StartupNotice("جارٍ تنزيل التحديث "+tag);
     await client.DownloadFileTaskAsync(new Uri("https://github.com/"+repo+"/releases/download/"+tag+"/"+asset),zip);
     await System.Threading.Tasks.Task.Run(()=>StageZip(zip,digest,work,full));
     File.Delete(zip);
     if(!manual&&(!File.Exists(AutoFile)||File.Exists(PinFile)))return;
     QueueUpdate(work,engine);return;
    }
    throw new InvalidDataException("Missing ZIP");
   }
  }catch(Exception e){Log("portable-check",e);if(manual)Alert("تعذّر تنزيل التحديث أو التحقق منه. بقي الإصدار الحالي كما هو.");}
  finally{updating=false;}
 }
 static void PortableUpdates(ContextMenuStrip menu,Process engine){
  menu.Items.Add("تحديث النسخة المحمولة",null,delegate{if(Unlock())GetPortableUpdate(true,engine);});
  var auto=new ToolStripMenuItem("التحديث تلقائيًا عند التشغيل دون قفل PIN"){CheckOnClick=true,Checked=File.Exists(AutoFile)};
  auto.Click+=delegate{Safe(()=>{
   if(!Unlock()){auto.Checked=File.Exists(AutoFile);return;}
   if(auto.Checked)File.WriteAllText(AutoFile,"1");else File.Delete(AutoFile);
  });};
  menu.Items.Add(auto);
  var back=new ToolStripMenuItem("الرجوع إلى الإصدار السابق"){Enabled=File.Exists(Path.Combine(PreviousPortable,"DumpCat.exe"))};
  back.Click+=delegate{Safe(()=>{
   if(updating||!Unlock()||MessageBox.Show("الرجوع إلى ملفات البرنامج السابقة مع إبقاء البيانات الحالية وإيقاف التحديث التلقائي؟",Name,MessageBoxButtons.YesNo)!=DialogResult.Yes)return;
   CheckPackage(PreviousPortable,PortableRuntime!=null,true);
   File.Delete(AutoFile);
   string work=Directory.CreateDirectory(Path.Combine(Root,"swap-"+Guid.NewGuid().ToString("N"))).FullName;
   File.WriteAllText(Path.Combine(work,"rollback"),"1");
   QueueUpdate(work,engine);
  });};
  menu.Items.Add(back);
  if(auto.Checked){
   var later=new System.Windows.Forms.Timer{Interval=15000};
   later.Tick+=delegate{later.Dispose();if(File.Exists(AutoFile)&&!engine.HasExited)GetPortableUpdate(false,engine);};
   menu.Disposed+=delegate{later.Dispose();};
   later.Start();
  }
 }
#endif
}
