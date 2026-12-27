using System;
using System.IO;
using System.Windows.Forms;
using System.Drawing;
using System.Diagnostics;
using System.Security.Cryptography;
using System.Text;
using System.Threading;
using System.Reflection;
using System.IO.Compression;
using Microsoft.Win32;
using System.Linq;

static partial class Desktop {
 const string Version="2.6.0";
#if PORTABLE
 const string Name="OraxBAK Portable";
 const string StartupKey="DumpCat Portable";
#else
 const string Name="OraxBAK";
 const string StartupKey="DumpCat Arabic";
#endif
 static string Home;
 const string RunKey=@"Software\Microsoft\Windows\CurrentVersion\Run";
 const string UninstallKey=@"Software\Microsoft\Windows\CurrentVersion\Uninstall\DumpCatArabic";
#if PORTABLE
 static string Root=Path.Combine(PortableFolder,"Profile");
 static string Bin {get{return Path.Combine(PortableFolder,"Engine");}}
#else
 static string Root=Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),"DumpCat-Arabic");
 static string Bin {get{return Path.Combine(Root,"app",Version);}}
#endif
 static string Data {get{return Path.Combine(Root,"data");}}
 static string Key {get{return Path.Combine(Root,"desktop.bin");}}
 static string Launcher {get{return Path.Combine(Bin,"DumpCat.exe");}}
 static string Link {get{return Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.DesktopDirectory),Name+".lnk");}}
#if PORTABLE
 static string Signal=PortableSignal();
#else
 static string Signal="Local\\DumpCatOpen-"+System.Security.Principal.WindowsIdentity.GetCurrent().User.Value;
#endif
 static readonly Color Blue=Color.FromArgb(0,105,217),Ink=Color.FromArgb(9,41,88);
 static string Quote(string s){return "\""+s+"\"";}
 static void Alert(string text){MessageBox.Show(text,Name,MessageBoxButtons.OK,MessageBoxIcon.Information,MessageBoxDefaultButton.Button1,MessageBoxOptions.RtlReading|MessageBoxOptions.RightAlign);}
 static void AutoStart(bool on){
  using(var reg=Registry.CurrentUser.CreateSubKey(RunKey)){
   if(on)reg.SetValue(StartupKey,Quote(Launcher)+" --background");else reg.DeleteValue(StartupKey,false);
  }
 }
 static bool Running(bool open){
  EventWaitHandle ev;
  if(!EventWaitHandle.TryOpenExisting(Signal,out ev))return false;
  using(ev){if(open)ev.Set();return true;}
 }
 static void SetLink(string file,string target){
  dynamic sh=Activator.CreateInstance(Type.GetTypeFromProgID("WScript.Shell"));
  dynamic l=sh.CreateShortcut(file);l.TargetPath=target;l.WorkingDirectory=Path.GetDirectoryName(target);l.IconLocation=target+",0";l.Description=Name;l.Save();
 }
 static void Extract(string destination){
  Directory.CreateDirectory(destination);
  foreach(string name in new[]{"DumpCat.exe","Microsoft.Web.WebView2.Core.dll","Microsoft.Web.WebView2.WinForms.dll","WebView2Loader.dll","DumpCat-Arabic.exe","syncthing.exe","syncthing-notices.txt","7za.exe","7zip-license.txt","LICENSE","NOTICE","THIRD_PARTY_NOTICES.md","README.ar.md"}){
   var target=Path.Combine(destination,name);
   using(var input=Assembly.GetExecutingAssembly().GetManifestResourceStream(name+".gz"))
   using(var zip=new GZipStream(input,CompressionMode.Decompress))
   using(var output=File.Create(target))zip.CopyTo(output);
  }
 }
 static string warnings="";
 static void Log(string step,Exception ex){
  try{File.AppendAllText(Path.Combine(Root,"desktop.log"),DateTime.Now.ToString("s")+" "+Version+" "+step+" "+ex.GetType().Name+" "+ex.HResult+Environment.NewLine);}catch{}
 }
 static bool StartupEnabled(){
  try{return Registry.GetValue(@"HKEY_CURRENT_USER\"+RunKey,StartupKey,null)!=null;}
  catch(Exception ex){Log("read-startup",ex);return false;}
 }
 static bool ExistingInstall(){
  return File.Exists(Key)||File.Exists(Path.Combine(Data,"dumpcat.db"))||Directory.Exists(Path.Combine(Root,"app"));
 }
 static Process[] InstalledProcesses(string name){
  var parent=Path.GetFullPath(Path.Combine(Root,"app"));
  var matches=new System.Collections.Generic.List<Process>();
  foreach(var p in Process.GetProcessesByName(name)){
   try{
    if(p.SessionId==Process.GetCurrentProcess().SessionId){
     var path=p.MainModule.FileName;
     if(String.Equals(Path.GetDirectoryName(Path.GetDirectoryName(path)),parent,StringComparison.OrdinalIgnoreCase)){
      matches.Add(p);continue;
     }
    }
   }catch(InvalidOperationException){}catch(System.ComponentModel.Win32Exception){}
   p.Dispose();
  }
  return matches.ToArray();
 }
 [System.Runtime.InteropServices.DllImport("user32.dll",SetLastError=true)]
 static extern bool PostThreadMessage(uint thread,uint message,IntPtr w,IntPtr l);
 static void CheckIdle(string staging){
   var db=Path.Combine(Data,"dumpcat.db");
   if(File.Exists(db)){
    var check=new ProcessStartInfo(Path.Combine(staging,"DumpCat-Arabic.exe"),"desktop-idle "+Quote(db)){CreateNoWindow=true,UseShellExecute=false};
    using(var test=Process.Start(check)){
     if(!test.WaitForExit(15000)||test.ExitCode!=0)
      throw new Exception("تأجّل التحديث لحماية البيانات. انتظر انتهاء المهام الجارية ثم أعد المحاولة.");
    }
   }
 }
 static void StopPrevious(string staging){
  var apps=InstalledProcesses("DumpCat");
  var engines=InstalledProcesses("DumpCat-Arabic");
  try{
   if(apps.Length==0&&engines.Length==0&&!Running(false)&&!Managed)return;
   // In service mode a second process in the installation folder relays the desktop pipe.
   if(apps.Length>(Managed?2:1)||engines.Length>1||(apps.Length==0&&!Managed))throw new Exception("تعذّر تحديد نسخة البرنامج المشغّلة بأمان.");
   CheckIdle(staging);
   if(apps.Length==0&&Managed){StopService();return;}
   EventWaitHandle stop;
   if(EventWaitHandle.TryOpenExisting(Signal+"-update",out stop))using(stop)stop.Set();
   else{
    // Legacy launchers run the Windows message loop on the initial thread.
    var thread=apps[0].Threads.Cast<ProcessThread>().OrderBy(t=>t.StartTime).First();
    if(!PostThreadMessage((uint)thread.Id,0x0012,IntPtr.Zero,IntPtr.Zero))
     throw new Exception("تعذّر إرسال طلب الإغلاق للنسخة السابقة.");
   }
   foreach(var p in apps.Concat(engines))
    if(!p.WaitForExit(65000))throw new Exception("لم يكتمل إغلاق النسخة السابقة. أعد المحاولة بعد قليل.");
   if(Managed){
    // Service jobs can start while the previous window and relay are exiting.
    try{CheckIdle(staging);}
    catch{if(Previous!=null)Process.Start(Path.Combine(Previous,"DumpCat.exe"));throw;}
    StopService();
   }
   if(Running(false))throw new Exception("النسخة السابقة لا تزال تعمل.");
  }finally{foreach(var p in apps.Concat(engines))p.Dispose();}
 }
 // Windows may retain a transient scan or an image handle after process exit.
 // Never bypass a lock, change ACLs, or replace an occupied destination.
 static void MovePayload(string source,string target){
  for(int attempt=0;;attempt++){
   try{Directory.Move(source,target);return;}
   catch(IOException ex){
    int code=ex.HResult&65535;
    if(attempt>=30||(code!=5&&code!=32&&code!=33)||Directory.Exists(target))throw;
   }
   catch(UnauthorizedAccessException){if(attempt>=30||Directory.Exists(target))throw;}
   Thread.Sleep(250);
  }
 }
 static Process Install(bool startup,string signal){
  warnings="";Switched=false;Repair=null;Previous=ReadPrevious();

  var temp=Bin+"-"+Guid.NewGuid().ToString("N");
  try{
   Extract(temp);
   StopPrevious(temp);
   Directory.CreateDirectory(Data);
   Switched=true;
   if(Directory.Exists(Bin)){Repair=Bin+".repair-"+Guid.NewGuid().ToString("N");MovePayload(Bin,Repair);}
   MovePayload(temp,Bin);
  }finally{
   try{if(Directory.Exists(temp))Directory.Delete(temp,true);}
   catch(IOException e){Log("staging-cleanup",e);}
   catch(UnauthorizedAccessException e){Log("staging-cleanup",e);}
  }
  ConfigureService();
  return Process.Start(new ProcessStartInfo(Launcher,"--setup "+signal){WorkingDirectory=Bin,UseShellExecute=false});
 }
 static void RetireLegacyShortcut(){
  if(String.IsNullOrEmpty(Previous)||!File.Exists(Link))return;
  var old=Path.Combine(Path.GetDirectoryName(Link),"DumpCat Arabic.lnk");
  if(!File.Exists(old)||(File.GetAttributes(old)&FileAttributes.ReparsePoint)!=0)return;
  dynamic sh=Activator.CreateInstance(Type.GetTypeFromProgID("WScript.Shell"));
  dynamic link=sh.CreateShortcut(old);
  if(String.Equals((string)link.TargetPath,Path.Combine(Previous,"DumpCat.exe"),StringComparison.OrdinalIgnoreCase)
     &&String.IsNullOrEmpty((string)link.Arguments)&&(string)link.Description=="DumpCat Arabic")
   File.Delete(old);
 }
 static void CommitInstall(bool startup){
  try{SetLink(Link,Launcher);RetireLegacyShortcut();}catch(Exception ex){Log("shortcut",ex);warnings+=" اختصار سطح المكتب.";}
  try{AutoStart(startup);}catch(Exception ex){Log("startup",ex);warnings+=" بدء التشغيل التلقائي.";}
  try{using(var k=Registry.CurrentUser.CreateSubKey(UninstallKey)){
   k.SetValue("DisplayName",Name);k.SetValue("DisplayVersion",Version);k.SetValue("DisplayIcon",Launcher);
   k.SetValue("UninstallString",Quote(Launcher)+" --uninstall");k.SetValue("InstallLocation",Bin);
  }}catch(Exception ex){Log("uninstall-entry",ex);warnings+=" التسجيل في قائمة التطبيقات.";}
  Switched=false;CleanVersions();
 }
#if SETUP
 static bool HasRuntime(){
  const string key=@"Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}";
  foreach(string prefix in new[]{@"HKEY_CURRENT_USER\Software\",@"HKEY_LOCAL_MACHINE\SOFTWARE\WOW6432Node\"}){
   try{
    System.Version v;
    if(System.Version.TryParse(Registry.GetValue(prefix+key,"pv",null) as string,out v)&&v>new System.Version(0,0,0,0))return true;
   }catch(Exception ex){Log("runtime-check",ex);}
  }
  // Some managed devices restrict registry reads.
  foreach(var folder in new[]{Environment.SpecialFolder.ProgramFilesX86,Environment.SpecialFolder.LocalApplicationData}){
   try{
    string dir=Path.Combine(Environment.GetFolderPath(folder),@"Microsoft\EdgeWebView\Application");
    if(Directory.Exists(dir))foreach(var sub in Directory.GetDirectories(dir)){
     System.Version version;
     if(System.Version.TryParse(Path.GetFileName(sub),out version)&&File.Exists(Path.Combine(sub,"msedgewebview2.exe")))return true;
    }
   }catch(Exception ex){Log("runtime-files",ex);}
  }
  return false;
 }
 static int RunHidden(ProcessStartInfo start,int seconds){
  start.UseShellExecute=false;start.CreateNoWindow=true;
  using(var proc=Process.Start(start)){
   if(!proc.WaitForExit(seconds*1000))throw new TimeoutException("استغرقت عملية إعداد WebView2 وقتًا طويلًا. انتظر قليلًا ثم أعد المحاولة.");
   return proc.ExitCode;
  }
 }
 [System.Runtime.InteropServices.StructLayout(System.Runtime.InteropServices.LayoutKind.Sequential,CharSet=System.Runtime.InteropServices.CharSet.Unicode)]
 struct TrustFile {
  public uint size;
  public string path;
  public IntPtr handle,subject;
 }
 [System.Runtime.InteropServices.StructLayout(System.Runtime.InteropServices.LayoutKind.Sequential)]
 struct TrustData {
  public uint size;
  public IntPtr policy,client;
  public uint ui,revocation,choice;
  public IntPtr file;
  public uint action;
  public IntPtr state,url;
  public uint flags,context;
  public IntPtr settings;
 }
 [System.Runtime.InteropServices.DllImport("wintrust.dll",ExactSpelling=true)]
 static extern int WinVerifyTrust(IntPtr window,ref Guid action,ref TrustData data);
 static void VerifyMicrosoft(string file){
  var id=new Guid("00AAC56B-CD44-11D0-8CC2-00C04FC295EE");
  var input=new TrustFile{size=(uint)System.Runtime.InteropServices.Marshal.SizeOf(typeof(TrustFile)),path=file};
  IntPtr ptr=System.Runtime.InteropServices.Marshal.AllocHGlobal((int)input.size);
  System.Runtime.InteropServices.Marshal.StructureToPtr(input,ptr,false);
  try{
   var data=new TrustData{size=(uint)System.Runtime.InteropServices.Marshal.SizeOf(typeof(TrustData)),ui=2,choice=1,file=ptr,flags=0x1000};
   int status=WinVerifyTrust(new IntPtr(-1),ref id,ref data);
   if(status!=0)throw new Exception("تعذّر التحقق من توقيع Microsoft. لم يتم تشغيل الملف. "+status.ToString("X8"));
   using(var cert=new System.Security.Cryptography.X509Certificates.X509Certificate2(System.Security.Cryptography.X509Certificates.X509Certificate.CreateFromSignedFile(file))){
    if(cert.GetNameInfo(System.Security.Cryptography.X509Certificates.X509NameType.SimpleName,false)!="Microsoft Corporation")
     throw new Exception("الملف غير صادر عن Microsoft.");
   }
  }finally{
   System.Runtime.InteropServices.Marshal.DestroyStructure(ptr,typeof(TrustFile));
   System.Runtime.InteropServices.Marshal.FreeHGlobal(ptr);
  }
 }
 static void EnsureRuntime(Func<bool> installed,Action<string> progress){
  if(installed())return;
  var dir=Path.Combine(Path.GetTempPath(),"DumpCat-"+Guid.NewGuid().ToString("N"));
  Directory.CreateDirectory(dir);
#if LITE
  string file=Path.Combine(dir,"MicrosoftEdgeWebview2Setup.exe");
#else
  string file=Path.Combine(dir,"MicrosoftEdgeWebView2RuntimeInstallerX64.exe");
#endif
  try{
#if LITE
   progress("جارٍ تنزيل WebView2 من Microsoft…");
   System.Net.ServicePointManager.SecurityProtocol|=System.Net.SecurityProtocolType.Tls12;
   var request=System.Net.WebRequest.Create("https://go.microsoft.com/fwlink/p/?LinkId=2124703");
   request.Timeout=90000;
   try{
    using(var response=request.GetResponse())
    using(var input=response.GetResponseStream())
    using(var output=new FileStream(file,FileMode.CreateNew,FileAccess.Write,FileShare.None)){
     if(response.ResponseUri.Scheme!="https")throw new System.Net.WebException();
     input.CopyTo(output);
    }
   }catch(System.Net.WebException){throw new Exception("تعذّر تنزيل WebView2. تحقق من الإنترنت أو استخدم النسخة الكاملة.");}
#else
   progress("جارٍ استخراج WebView2 من ملف التثبيت…");
   using(var input=Assembly.GetExecutingAssembly().GetManifestResourceStream("WebView2.x64.exe")){
    if(input==null||input.Length<50000000)throw new Exception("حزمة WebView2 المدمجة غير مكتملة. أعد تنزيل المثبّت.");
    using(var output=new FileStream(file,FileMode.CreateNew,FileAccess.Write,FileShare.None))input.CopyTo(output);
   }
#endif
   progress("جارٍ التحقق من توقيع Microsoft…");
   using(var guard=File.Open(file,FileMode.Open,FileAccess.Read,FileShare.Read)){
    VerifyMicrosoft(file);
    progress("جارٍ تثبيت WebView2 تلقائيًا. قد يستغرق ذلك بضع دقائق…");
    int result=RunHidden(new ProcessStartInfo(file,"/silent /install"){WorkingDirectory=dir},600);
    for(int i=0;i<15;i++){if(installed())return;Thread.Sleep(1000);}
    throw new Exception("لم يكتمل تثبيت WebView2. تحقق من الإنترنت وصلاحيات التثبيت ثم أعد المحاولة. رمز النتيجة "+result);
   }
  }finally{
   try{File.Delete(file);Directory.Delete(dir);}catch(Exception ex){Log("runtime-cleanup",ex);}
  }
 }
#endif
 static bool? startupChoice;
 static string elevateArgs;
 static void Setup(){
  using(var form=new Form{Text="تثبيت OraxBAK",ClientSize=new Size(500,437),FormBorderStyle=FormBorderStyle.FixedDialog,MaximizeBox=false,StartPosition=FormStartPosition.CenterScreen,BackColor=Color.White,ForeColor=Ink,RightToLeft=RightToLeft.Yes,Icon=Icon.ExtractAssociatedIcon(Application.ExecutablePath)}){
   // Use a Windows font and native GDI text rendering for all installer controls.
   var family=SystemFonts.MessageBoxFont.FontFamily;
   form.Font=new Font(family,11);
   var pic=new PictureBox{Bounds=new Rectangle(396,26,74,74),SizeMode=PictureBoxSizeMode.Zoom,Image=Image.FromStream(Assembly.GetExecutingAssembly().GetManifestResourceStream("logo.png"))};
   var title=new Label{Text="OraxBAK",Bounds=new Rectangle(28,29,350,49),Font=new Font(family,21,FontStyle.Bold)};
   var version=new Label{Text="Windows x64   ·   "+Version,Bounds=new Rectangle(24,77,350,30),ForeColor=Blue};
   var info=new Label{Text="سيُضاف اختصار إلى سطح المكتب. يُثبّت WebView2 من الحزمة المدمجة عند الحاجة دون إنترنت. تُحفظ بياناتك وحساباتك السابقة.",Bounds=new Rectangle(28,124,440,92)};
   var auto=new CheckBox{Text="تشغيل في الخلفية عند تسجيل الدخول إلى ويندوز",Checked=true,Bounds=new Rectangle(28,222,442,42)};
   var ok=new Button{Text="تثبيت وفتح البرنامج",Bounds=new Rectangle(200,358,270,52),BackColor=Blue,ForeColor=Color.White,FlatStyle=FlatStyle.Flat};
   var cancel=new Button{Text="إلغاء",Bounds=new Rectangle(30,358,152,52),FlatStyle=FlatStyle.Flat,DialogResult=DialogResult.Cancel};
   bool update=ExistingInstall();
#if LITE
   version.Text+=" · Lite";
   info.Text="سيُضاف اختصار إلى سطح المكتب. يُنزّل WebView2 من Microsoft عند الحاجة فقط.";
#endif
   if(update){
    title.Text="تحديث OraxBAK";ok.Text="تحديث وفتح البرنامج";
    info.Text=File.Exists(Launcher)?"إصلاح البرنامج وإعادة فتحه مع الاحتفاظ بالبيانات والإعدادات. انتظر اكتمال المهام الجارية.":"سيُغلق البرنامج تلقائيًا ويُعاد فتحه مع الاحتفاظ ببياناتك وإعداداتك. إذا كانت هناك مهمة جارية فانتظر اكتمالها.";
    auto.Checked=StartupEnabled();
   }
   if(startupChoice.HasValue)auto.Checked=startupChoice.Value;
   bool managed=Managed;
   var mode=new ComboBox{Name="EngineMode",DropDownStyle=ComboBoxStyle.DropDownList,Bounds=new Rectangle(28,290,442,38)};
   mode.Items.AddRange(new object[]{"تشغيل عادي مع حسابي","خدمة ويندوز قبل تسجيل الدخول (يتطلب مسؤولًا)"});
   mode.SelectedIndex=EnableService||(!DisableService&&managed)?1:0;
   var caption=new Label{Text="وضع تشغيل محرّك النسخ",Bounds=new Rectangle(28,260,440,29)};
   var original=info.Text;
   Action explain=delegate{
    bool service=mode.SelectedIndex==1;
    auto.Text=service?"إظهار أيقونة البرنامج عند تسجيل الدخول":"تشغيل في الخلفية عند تسجيل الدخول إلى ويندوز";
    info.Text=service?"تعمل المهام حتى عند تسجيل الخروج. يحتاج حساب الخدمة إلى صلاحيات قواعد البيانات ومجلدات النسخ.":managed?"سيعود المحرك إلى وضع المستخدم بعد تسجيل الدخول.":original;
   };
   explain();mode.SelectedIndexChanged+=delegate{explain();};
   if(EnableService||DisableService)info.Text=EnableService?"سيعمل المحرك قبل تسجيل الدخول بحساب خدمة مستقل. تأكد من صلاحياته على مجلدات النسخ وقواعد البيانات.":"سيعود المحرك إلى وضع المستخدم بعد تسجيل الدخول.";
   bool done=false,busy=false;
   form.FormClosing+=(s,e)=>{if(busy&&e.CloseReason==CloseReason.UserClosing)e.Cancel=true;};
   ok.Click+=async delegate{
    if(done){try{if(!Running(true))Process.Start(Launcher);}catch(Exception ex){Alert(ex.Message);}return;}
    EnableService=mode.SelectedIndex==1&&!managed;
    DisableService=mode.SelectedIndex==0&&managed;
    if((managed||EnableService)&&!Elevated){
     elevateArgs=(mode.SelectedIndex==1?"--service":"--no-service")+" --owner="+Sid+(auto.Checked?" --startup-on":" --startup-off");
     form.Close();return;
    }
    busy=true;ok.Enabled=cancel.Enabled=auto.Enabled=mode.Enabled=false;
    try{
#if SETUP

     info.Text="جارٍ التحقق من WebView2…";
     await System.Threading.Tasks.Task.Run(()=>EnsureRuntime(HasRuntime,message=>form.Invoke(new Action(()=>info.Text=message))));
#endif
     info.Text=update?"جارٍ تجهيز التحديث وإغلاق النسخة السابقة…":"جارٍ استخراج ملفات البرنامج وإعداد الاختصار…";info.Refresh();
     string id=Guid.NewGuid().ToString("N");
     bool startAtLogin=auto.Checked;
     using(var opened=new EventWaitHandle(false,EventResetMode.ManualReset,@"Local\DumpCatSetup-"+id))
     using(var child=await System.Threading.Tasks.Task.Run(()=>Install(startAtLogin,id))){
      info.Text="جارٍ تشغيل الخادم المحلي وفتح لوحة التحكم…";
      for(int i=0;!opened.WaitOne(0);i++){
       if(child.HasExited)throw new Exception("توقف تشغيل البرنامج. راجع رسالة التشغيل ثم أعد المحاولة.");
       if(i>=300)throw new Exception("لم تصل إشارة الجاهزية خلال دقيقة. تحقق من أيقونة البرنامج بجانب الساعة.");
       await System.Threading.Tasks.Task.Delay(200);
      }
     }
     CommitInstall(startAtLogin);
     done=true;title.Text=update?"اكتمل التحديث":"اكتمل التثبيت";auto.Visible=caption.Visible=mode.Visible=false;info.Height=150;
     info.Text="البرنامج يعمل في نافذة مستقلة. يمكنك فتحه لاحقًا من اختصار سطح المكتب.";
     if(warnings!="")info.Text+="\nتعذّر إعداد ما يلي"+warnings;
     ok.Text="فتح البرنامج";cancel.Text="إنهاء";
    }catch(Exception ex){Log("install",ex);try{Revert();}catch(Exception error){Log("revert",error);}info.Text="تعذّر إكمال التثبيت.";Alert(ex.Message);ok.Text="إعادة المحاولة";}
    finally{busy=false;ok.Enabled=cancel.Enabled=auto.Enabled=mode.Enabled=true;}
   };
   form.Controls.AddRange(new Control[]{pic,title,version,info,auto,caption,mode,ok,cancel});form.AcceptButton=ok;form.CancelButton=cancel;Application.Run(form);
  }
 }
 static void Uninstall(){
  if(Running(false)){Alert("أغلق البرنامج من أيقونته بجانب الساعة ثم أعد المحاولة.");return;}
  if(MessageBox.Show("إزالة البرنامج والاختصار مع الاحتفاظ بالبيانات والنسخ الاحتياطية؟",Name,MessageBoxButtons.YesNo)!=DialogResult.Yes)return;
  if(Managed){Alert("عطّل وضع الخدمة أولًا بتشغيل المثبّت مع --no-service.");return;}
  AutoStart(false);if(File.Exists(Link))File.Delete(Link);
  Registry.CurrentUser.DeleteSubKeyTree(UninstallKey,false);
  foreach(var n in new[]{"Microsoft.Web.WebView2.Core.dll","Microsoft.Web.WebView2.WinForms.dll","WebView2Loader.dll","DumpCat-Arabic.exe","syncthing.exe","syncthing-notices.txt","7za.exe","7zip-license.txt","LICENSE","NOTICE","README.ar.md","THIRD_PARTY_NOTICES.md"})File.Delete(Path.Combine(Bin,n));
  Alert("تم إيقاف التشغيل التلقائي وإزالة البرنامج. احتفظنا ببياناتك في "+Root);
 }
 static string Secret(bool create){
  if(!File.Exists(Key)&&create){
   byte[] password=new byte[32];using(var random=RandomNumberGenerator.Create())random.GetBytes(password);
   var bytes=ProtectedData.Protect(password,null,DataProtectionScope.CurrentUser);
   using(var output=File.Open(Key,FileMode.CreateNew,FileAccess.Write,FileShare.None))output.Write(bytes,0,bytes.Length);
  }
  if(!File.Exists(Key))return "";
  return Convert.ToBase64String(ProtectedData.Unprotect(File.ReadAllBytes(Key),null,DataProtectionScope.CurrentUser));
 }
 static Process Server(){
  if(Managed)return Process.Start(new ProcessStartInfo(Launcher,"--relay"){UseShellExecute=false,CreateNoWindow=true,RedirectStandardInput=true,RedirectStandardOutput=true,RedirectStandardError=true});
  return Engine(Bin,Path.Combine(Root,"desktop.env"));
 }
 static Process Engine(string folder,string envFile){
  var si=new ProcessStartInfo(Path.Combine(folder,"DumpCat-Arabic.exe"),"serve -config "+Quote(envFile)+" -data-dir "+Quote(Data)+" -listen 127.0.0.1:6369"){
    CreateNoWindow=true,UseShellExecute=false,WorkingDirectory=folder,RedirectStandardInput=true,RedirectStandardOutput=true,RedirectStandardError=true
  };
  foreach(var k in si.EnvironmentVariables.Keys.Cast<string>().ToArray())if(k.StartsWith("DUMPCAT_",StringComparison.OrdinalIgnoreCase))si.EnvironmentVariables.Remove(k);
  si.EnvironmentVariables["DUMPCAT_DESKTOP"]="1";
  return Process.Start(si);
 }
 static string setupId;
#if !SETUP
 static Form window;
 static async void Browse(string url){
  if(window!=null&&!window.IsDisposed){
   if(window.WindowState==FormWindowState.Minimized)window.WindowState=FormWindowState.Normal;
   window.Show();window.Activate();return;
  }
  var f=new Form{Text=Name,StartPosition=FormStartPosition.CenterScreen,Size=new Size(1180,800),Icon=Icon.ExtractAssociatedIcon(Application.ExecutablePath)};
  window=f;
#if PORTABLE
  f.FormClosed+=PortableWindowClosed;
#endif
  try{
   var view=new Microsoft.Web.WebView2.WinForms.WebView2{Dock=DockStyle.Fill};
   f.Controls.Add(view);f.Show();
#if PORTABLE
   var env=await Microsoft.Web.WebView2.Core.CoreWebView2Environment.CreateAsync(PortableRuntime,Path.Combine(Root,"WebView"));
#else
   var env=await Microsoft.Web.WebView2.Core.CoreWebView2Environment.CreateAsync(null,Path.Combine(Root,"WebView"));
#endif
   if(f.IsDisposed)return;
   await view.EnsureCoreWebView2Async(env);
   var core=view.CoreWebView2;
   core.NavigationStarting+=(sender,e)=>{if(!e.Uri.StartsWith(Home,StringComparison.OrdinalIgnoreCase)&&!e.Uri.StartsWith("blob:"+Home,StringComparison.OrdinalIgnoreCase))e.Cancel=true;};
   core.NewWindowRequested+=(sender,e)=>{
    e.Handled=true;
    if(e.Uri.StartsWith("https://",StringComparison.OrdinalIgnoreCase))
     try{Process.Start(new ProcessStartInfo(e.Uri){UseShellExecute=true});}catch(Exception ex){Log("link",ex);}
   };
   core.NavigationCompleted+=(sender,e)=>{
    if(e.IsSuccess){
     ConfirmWindow();
#if PORTABLE
     FirstPortableWindow();
#endif
    }
    else if(!f.IsDisposed)Alert("تعذّر تحميل واجهة التطبيق. أغلق النافذة وأعد فتحها.");
   };
   var serializer=new System.Web.Script.Serialization.JavaScriptSerializer();
   string prefs=Path.Combine(Root,"preferences.json");
   var pref=new System.Collections.Generic.Dictionary<string,string>();
   try{if(File.Exists(prefs))pref=serializer.Deserialize<System.Collections.Generic.Dictionary<string,string>>(File.ReadAllText(prefs));}catch{ }
   core.WebMessageReceived+=(sender,e)=>{
    if(!e.Source.StartsWith(Home,StringComparison.OrdinalIgnoreCase))return;
    try{
     if(e.TryGetWebMessageAsString()=="pick-folder"){
      using(var pick=new FolderBrowserDialog{Description="اختر مجلدًا محليًا",ShowNewFolderButton=true}){
       var chosen=pick.ShowDialog(f)==DialogResult.OK?pick.SelectedPath:"";
       core.PostWebMessageAsJson(serializer.Serialize(new {folder=chosen}));
      }
      return;
     }
     var pair=e.TryGetWebMessageAsString().Split('=');
     if(pair.Length==2&&((pair[0]=="dumpcat-theme"&&new[]{"auto","light","dark"}.Contains(pair[1]))||(pair[0]=="dumpcat-language"&&new[]{"ar","en"}.Contains(pair[1])))){
      pref[pair[0]]=pair[1];File.WriteAllText(prefs,serializer.Serialize(pref));
     }
    }catch(Exception ex){Log("preferences",ex);}
   };
   await core.AddScriptToExecuteOnDocumentCreatedAsync("if(location.origin+'/'==="+serializer.Serialize(Home)+"){try{const p="+serializer.Serialize(pref)+";for(const k of ['dumpcat-theme','dumpcat-language'])if(p[k])localStorage.setItem(k,p[k]);const save=Storage.prototype.setItem;Storage.prototype.setItem=function(k,v){save.call(this,k,v);if(k==='dumpcat-theme'||k==='dumpcat-language')chrome.webview.postMessage(k+'='+v)}}catch{}}");
   core.Navigate(url);
  }catch(Exception ex){
   if(f.IsDisposed)return;
   Log("webview",ex);f.Close();
   Alert("تعذّر فتح نافذة التطبيق. تحقق من تثبيت Microsoft Edge WebView2 Runtime ثم أعد المحاولة.");
   if(setupId!=null)Application.ExitThread();
  }
 }
 static void ConfirmWindow(){
  if(setupId!=null){
   EventWaitHandle ack;
   if(EventWaitHandle.TryOpenExisting(@"Local\DumpCatSetup-"+setupId,out ack))using(ack)ack.Set();
   setupId=null;
  }
 }
 static void Launch(bool silent){
  bool first;
  using(var ev=new EventWaitHandle(false,EventResetMode.AutoReset,Signal,out first)){
   if(!first){if(!silent)ev.Set();return;}
   Directory.CreateDirectory(Data);
   using(var updateStop=new EventWaitHandle(false,EventResetMode.AutoReset,Signal+"-update")){
    int retries=0;
    for(;;){
     Home=null;
     bool retry=false;
     DateTime began=DateTime.UtcNow;
     using(var proc=Server())
   using(var tray=new NotifyIcon{Text=Name,Icon=Icon.ExtractAssociatedIcon(Application.ExecutablePath),Visible=true})
   using(var timer=new System.Windows.Forms.Timer{Interval=280}){
    proc.ErrorDataReceived+=(s,e)=>{if(e.Data==null)return;
     var line=e.Data.ToLowerInvariant();
     string reason=line.Contains("access is denied")?"صلاحيات المجلد":line.Contains("database is locked")?"قاعدة الإعدادات مشغولة":line.Contains("no space")?"مساحة القرص":line.Contains("bind:")?"تعذّر حجز المنفذ":line.Contains("failed")?"فشل في المحرك":null;
     if(reason!=null)Log(reason,new InvalidOperationException());
    };proc.BeginErrorReadLine();
    string ready=null;var responses=new System.Collections.Concurrent.ConcurrentQueue<string>();
    proc.OutputDataReceived+=(s,e)=>{if(e.Data!=null)responses.Enqueue(e.Data);};proc.BeginOutputReadLine();
    var nextPoll=DateTime.UtcNow.AddSeconds(4);string lastResult=null;
    bool requestedStop=false;bool pending=!silent,waiting=false,stopping=false;
    Action open=()=>{pending=true;};
    var menu=new ContextMenuStrip{RightToLeft=RightToLeft.Yes};
    menu.Items.Add("فتح لوحة التحكم",null,delegate{open();});
    AddTools(menu,proc);
#if PORTABLE
    AttachPortableMenu(menu,tray);
#else
    var startup=new ToolStripMenuItem("التشغيل عند دخول ويندوز"){Checked=StartupEnabled(),CheckOnClick=true};
    startup.Click+=delegate{try{AutoStart(startup.Checked);}catch(Exception ex){startup.Checked=!startup.Checked;Log("startup",ex);Alert("تعذّر تغيير إعداد بدء التشغيل في ويندوز.");}};menu.Items.Add(startup);
#endif
 
    menu.Items.Add("نسخ كلمة مرور الحساب التلقائي",null,delegate{
      if(!Unlock())return;var p=Secret(false);if(p==""){Alert("استخدم حسابك السابق لتسجيل الدخول.");return;}
      if(MessageBox.Show("نسخ كلمة المرور الأولية للمستخدم admin إلى الحافظة؟",Name,MessageBoxButtons.YesNo)==DialogResult.Yes)Clipboard.SetText(p);
    });
    menu.Items.Add(Managed?"إغلاق الواجهة فقط":"إيقاف البرنامج",null,delegate{
     if(!Managed&&MessageBox.Show("ستتوقف المهام المجدولة إلى أن تعيد فتح البرنامج. هل تريد المتابعة؟",Name,MessageBoxButtons.YesNo)!=DialogResult.Yes)return;
     if(proc.HasExited)return;
     requestedStop=true;menu.Enabled=false;
     proc.StandardInput.WriteLine(Managed?"STOP":"UPDATE");
    });
    tray.ContextMenuStrip=menu;tray.DoubleClick+=delegate{open();};
    timer.Tick+=delegate{
     if(proc.HasExited){
      timer.Stop();tray.Visible=false;
      if(PendingImport!=null&&proc.ExitCode==0)Safe(ApplyImport);
#if PORTABLE
      else if(PendingUpdate!=null&&requestedStop&&proc.ExitCode==0)Safe(ApplyUpdate);
#endif
      else if(!stopping&&!requestedStop&&PendingImport==null){
       retry=true;
       silent=!pending&&!waiting&&(window==null||window.IsDisposed);
       Log("engine-exit",new Exception("Exit code "+proc.ExitCode));
      }
      if(window!=null&&!window.IsDisposed)window.Dispose();
      window=null;Application.ExitThread();return;
     }
     if(stopping)return;
     try{
     if(!requestedStop&&updateStop.WaitOne(0)){requestedStop=true;menu.Enabled=false;proc.StandardInput.WriteLine("UPDATE");return;}
     if(!requestedStop&&PendingImport==null&&DateTime.UtcNow>=nextPoll){nextPoll=DateTime.UtcNow.AddSeconds(4);proc.StandardInput.WriteLine("STATUS");}
     if(ev.WaitOne(0))pending=true;
     string msg;
     while(responses.TryDequeue(out msg)){
      if(msg=="BUSY"){
#if PORTABLE
       PendingUpdate=null;
#endif
       requestedStop=false;menu.Enabled=true;PendingImport=null;Alert("لم يتوقف البرنامج لوجود مهام جارية أو في الانتظار. أعد المحاولة بعد اكتمالها.");continue;}
      if(msg=="STOPPING"){stopping=true;menu.Enabled=false;continue;}
      if(msg.StartsWith("BACKUPS ")){
       var result=msg.Split(' ');
       string summary=result.Length==4?"بدأت "+result[1]+" • تعمل مسبقًا "+result[2]+" • تعذّر البدء "+result[3]:"تعذّرت قراءة قائمة المهام.";
       if(msg=="BACKUPS 0 0 0")summary="لا توجد مهام نسخ مفعّلة.";
       tray.ShowBalloonTip(5000,Name,summary,result.Length!=4||result[3]!="0"?ToolTipIcon.Warning:ToolTipIcon.Info);
       continue;
      }
      if(msg.StartsWith("PROGRESS ")){
       var parts=msg.Split(' ');int percent;
       if(parts.Length!=4||!Int32.TryParse(parts[2],out percent))continue;
       percent=Math.Max(0,Math.Min(100,percent));
       WindowProgress(parts[1]=="1"?percent:0);
       string kind=parts[3]=="backup"?"نسخ":parts[3]=="restore"?"استعادة":parts[3]=="verify"?"تحقّق":parts[3]=="drill"?"اختبار استعادة":"نقل";
       tray.Text=Name+" • "+(parts[1]=="1"?kind:parts[1]+" مهام")+(parts[1]=="1"&&percent>0?" • "+percent+"%":"");
       if(parts[3]=="backup")lastResult="active";
      }
      if(msg=="IDLE"||msg.StartsWith("RESULT ")){WindowProgress(-1);tray.Text=Name;}
      if(msg.StartsWith("RESULT ")){
       tray.Text=Name;
       if(lastResult!=null&&msg!=lastResult&&!msg.EndsWith("running")&&!msg.EndsWith("queued")){
        bool good=msg.EndsWith("success");
        tray.ShowBalloonTip(5000,Name,good?"اكتمل النسخ الاحتياطي":"راجع نتيجة آخر نسخة احتياطية",good?ToolTipIcon.Info:ToolTipIcon.Warning);
       }
       lastResult=msg;
      }
      int port;
      if(Home==null&&msg.StartsWith("PORT ")&&int.TryParse(msg.Substring(5),out port)&&port>0&&port<=65535)Home="http://127.0.0.1:"+port+"/";
      if(msg=="READY NEW"||msg=="READY EXISTING")ready=msg;
      if(waiting&&(msg=="OPEN"||msg.StartsWith("OPEN "))){
       waiting=false;Browse(Home+(msg.Length>5?"#desktop="+msg.Substring(5):""));
      }
     }
     if(!stopping&&!requestedStop&&Home!=null&&ready!=null&&pending&&!waiting){
      pending=false;if(!Unlock()) {ConfirmWindow();return;} string p="";
      try{p=Secret(ready=="READY NEW");}catch(CryptographicException){Alert("تعذر فتح بيانات الدخول المحمية. استخدم حسابك لتسجيل الدخول.");}
      if(p.Length==0)Browse(Home);
      else{waiting=true;proc.StandardInput.WriteLine("OPEN "+p);}
     }
     }catch(IOException ex){Log("engine-pipe",ex);}
    };
    timer.Start();Application.Run();tray.Visible=false;
    menu.Dispose();
   }
   if(!retry)return;
   if(DateTime.UtcNow-began>TimeSpan.FromMinutes(3))retries=0;
   if(++retries>3){Alert("توقف المحرّك بعد ثلاث محاولات. راجع سجل التشخيص ثم أعد فتح البرنامج.");return;}
   if(updateStop.WaitOne(1000<<(retries-1)))return;
   Log("engine-restart",new Exception("Attempt "+retries));
    }
   }
  }
 }
#endif
 [STAThread] static void Main(string[] args){
  Application.EnableVisualStyles();Application.SetCompatibleTextRenderingDefault(false);
  try{
#if SETUP
   EnableService=args.Contains("--service");DisableService=args.Contains("--no-service");
   var expected=args.FirstOrDefault(arg=>arg.StartsWith("--owner=",StringComparison.Ordinal));
   if(expected!=null&&expected!="--owner="+Sid){Alert("استخدم الحساب نفسه بصلاحيات المسؤول لحماية بيانات التثبيت الحالي.");return;}
   if(args.Contains("--startup-on"))startupChoice=true;
   if(args.Contains("--startup-off"))startupChoice=false;
   bool owner;
   using(var gate=new Mutex(true,Signal+"-installer",out owner)){
    if(!owner){Alert("التثبيت قيد التشغيل بالفعل.");return;}
    Setup();
   }
   if(elevateArgs!=null){
    try{Process.Start(new ProcessStartInfo(Application.ExecutablePath,elevateArgs){UseShellExecute=true,Verb="runas"});}
    catch(System.ComponentModel.Win32Exception){Alert("لم تُمنح صلاحيات المسؤول. لم يتم تغيير التثبيت.");}
   }
#elif PORTABLE
   PreparePortable();
   Launch(args.Contains("--background"));
#else
   if(args.Length==3&&args[0]=="--engine-service"&&!Environment.UserInteractive){Root=args[1];System.ServiceProcess.ServiceBase.Run(new Host(args[2]));return;}
   if(args.Length==1&&args[0]=="--relay"){try{Relay();}catch(Exception ex){Log("service",ex);}return;}
   Guid id;
   if(args.Length==2&&args[0]=="--setup"&&Guid.TryParseExact(args[1],"N",out id))setupId=id.ToString("N");
   if(args.Contains("--uninstall"))Uninstall();else Launch(args.Contains("--background"));
#endif
  }catch(Exception ex){Log("launch",ex);Alert(ex.Message);}
 }
}
