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

static class Desktop {
 const string Version="1.9.0-ar.3";
 const string Name="DumpCat Arabic";
 const string Home="http://127.0.0.1:6369/";
 const string RunKey=@"Software\Microsoft\Windows\CurrentVersion\Run";
 const string UninstallKey=@"Software\Microsoft\Windows\CurrentVersion\Uninstall\DumpCatArabic";
 static string Root=Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),"DumpCat-Arabic");
 static string Bin {get{return Path.Combine(Root,"app",Version);}}
 static string Data {get{return Path.Combine(Root,"data");}}
 static string Key {get{return Path.Combine(Root,"desktop.bin");}}
 static string Launcher {get{return Path.Combine(Bin,"DumpCat.exe");}}
 static string Link {get{return Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.DesktopDirectory),Name+".lnk");}}
 static string Signal="Local\\DumpCatOpen-"+System.Security.Principal.WindowsIdentity.GetCurrent().User.Value;
 static readonly Color Blue=Color.FromArgb(0,105,217),Ink=Color.FromArgb(9,41,88);
 static string Quote(string s){return "\""+s+"\"";}
 static void Alert(string text){MessageBox.Show(text,Name,MessageBoxButtons.OK,MessageBoxIcon.Information,MessageBoxDefaultButton.Button1,MessageBoxOptions.RtlReading|MessageBoxOptions.RightAlign);}
 static void AutoStart(bool on){
  using(var reg=Registry.CurrentUser.CreateSubKey(RunKey)){
   if(on)reg.SetValue(Name,Quote(Launcher)+" --background");else reg.DeleteValue(Name,false);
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
  foreach(string name in new[]{"DumpCat.exe","DumpCat-Arabic.exe","LICENSE","NOTICE","THIRD_PARTY_NOTICES.md","README.ar.md"}){
   var target=Path.Combine(destination,name);
   using(var input=Assembly.GetExecutingAssembly().GetManifestResourceStream(name+".gz"))
   using(var zip=new GZipStream(input,CompressionMode.Decompress))
   using(var output=File.Create(target))zip.CopyTo(output);
  }
 }
 static void Install(bool startup){
  if(Running(false))throw new Exception("أغلق البرنامج من أيقونته بجانب الساعة ثم أعد التثبيت.");
  var temp=Bin+"-"+Guid.NewGuid().ToString("N");
  try{
   Extract(temp);
   Directory.CreateDirectory(Data);
   if(!Directory.Exists(Bin))Directory.Move(temp,Bin);
   else foreach(var file in Directory.GetFiles(temp))File.Copy(file,Path.Combine(Bin,Path.GetFileName(file)),true);
  }finally{if(Directory.Exists(temp))Directory.Delete(temp,true);}
  SetLink(Link,Launcher);
  AutoStart(startup);
  using(var k=Registry.CurrentUser.CreateSubKey(UninstallKey)){
   k.SetValue("DisplayName",Name);k.SetValue("DisplayVersion",Version);k.SetValue("DisplayIcon",Launcher);
   k.SetValue("UninstallString",Quote(Launcher)+" --uninstall");k.SetValue("InstallLocation",Bin);
  }
  Process.Start(Launcher);
 }
 static void Setup(){
  using(var form=new Form{Text="تثبيت DumpCat العربية",ClientSize=new Size(500,365),FormBorderStyle=FormBorderStyle.FixedDialog,MaximizeBox=false,StartPosition=FormStartPosition.CenterScreen,BackColor=Color.White,ForeColor=Ink,RightToLeft=RightToLeft.Yes,Icon=Icon.ExtractAssociatedIcon(Application.ExecutablePath)}){
   var fonts=new System.Drawing.Text.PrivateFontCollection();
   foreach(string weight in new[]{"Regular","Bold"}){
    using(var stream=Assembly.GetExecutingAssembly().GetManifestResourceStream(weight+".ttf")){
     if(stream==null)continue;
     var buf=new byte[stream.Length];stream.Read(buf,0,buf.Length);
     IntPtr mem=System.Runtime.InteropServices.Marshal.AllocCoTaskMem(buf.Length);
     System.Runtime.InteropServices.Marshal.Copy(buf,0,mem,buf.Length);
     fonts.AddMemoryFont(mem,buf.Length);
    }
   }
   var family=fonts.Families.Length>0?fonts.Families[0]:SystemFonts.MessageBoxFont.FontFamily;
   form.Font=new Font(family,12);
   var pic=new PictureBox{Bounds=new Rectangle(396,26,74,74),SizeMode=PictureBoxSizeMode.Zoom,Image=Image.FromStream(Assembly.GetExecutingAssembly().GetManifestResourceStream("logo.png"))};
   var title=new Label{Text="DumpCat العربية",Bounds=new Rectangle(28,29,350,49),Font=new Font(family,21,FontStyle.Bold)};
   var version=new Label{Text="Windows x64   ·   "+Version,Bounds=new Rectangle(24,77,350,30),ForeColor=Blue};
   var info=new Label{Text="سيُضاف اختصار إلى سطح المكتب. عند التثبيت لأول مرة، يفتح البرنامج بحساب تلقائي خاص بمستخدم ويندوز الحالي. تبقى حساباتك وبياناتك السابقة كما هي.",Bounds=new Rectangle(28,124,440,92)};
   var auto=new CheckBox{Text="تشغيل في الخلفية عند تسجيل الدخول إلى ويندوز",Checked=true,Bounds=new Rectangle(28,222,442,42)};
   var ok=new Button{Text="تثبيت وفتح البرنامج",Bounds=new Rectangle(200,286,270,52),BackColor=Blue,ForeColor=Color.White,FlatStyle=FlatStyle.Flat};
   var cancel=new Button{Text="إلغاء",Bounds=new Rectangle(30,286,152,52),FlatStyle=FlatStyle.Flat,DialogResult=DialogResult.Cancel};
   ok.Click+=delegate{ok.Enabled=false;try{Install(auto.Checked);form.Close();}catch(Exception ex){Alert(ex.Message);ok.Enabled=true;}};
   form.Controls.AddRange(new Control[]{pic,title,version,info,auto,ok,cancel});form.AcceptButton=ok;form.CancelButton=cancel;Application.Run(form);
  }
 }
 static void Uninstall(){
  if(Running(false)){Alert("أغلق البرنامج من أيقونته بجانب الساعة ثم أعد المحاولة.");return;}
  if(MessageBox.Show("إزالة البرنامج والاختصار مع الاحتفاظ بالبيانات والنسخ الاحتياطية؟",Name,MessageBoxButtons.YesNo)!=DialogResult.Yes)return;
  AutoStart(false);if(File.Exists(Link))File.Delete(Link);
  Registry.CurrentUser.DeleteSubKeyTree(UninstallKey,false);
  foreach(var n in new[]{"DumpCat-Arabic.exe","LICENSE","NOTICE","README.ar.md","THIRD_PARTY_NOTICES.md"})File.Delete(Path.Combine(Bin,n));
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
  var si=new ProcessStartInfo(Path.Combine(Bin,"DumpCat-Arabic.exe"),"serve -config "+Quote(Path.Combine(Root,"desktop.env"))+" -data-dir "+Quote(Data)+" -listen 127.0.0.1:6369"){
    CreateNoWindow=true,UseShellExecute=false,WorkingDirectory=Bin,RedirectStandardInput=true,RedirectStandardOutput=true,RedirectStandardError=true
  };
  foreach(var k in si.EnvironmentVariables.Keys.Cast<string>().ToArray())if(k.StartsWith("DUMPCAT_",StringComparison.OrdinalIgnoreCase))si.EnvironmentVariables.Remove(k);
  si.EnvironmentVariables["DUMPCAT_DESKTOP"]="1";
  return Process.Start(si);
 }
 static void Launch(bool silent){
  bool first;
  using(var ev=new EventWaitHandle(false,EventResetMode.AutoReset,Signal,out first)){
   if(!first){if(!silent)ev.Set();return;}
   Directory.CreateDirectory(Data);
   using(var proc=Server())
   using(var tray=new NotifyIcon{Text=Name,Icon=Icon.ExtractAssociatedIcon(Application.ExecutablePath),Visible=true})
   using(var timer=new System.Windows.Forms.Timer{Interval=280}){
    proc.ErrorDataReceived+=delegate{};proc.BeginErrorReadLine();
    string ready=null;var responses=new System.Collections.Concurrent.ConcurrentQueue<string>();
    proc.OutputDataReceived+=(s,e)=>{if(e.Data!=null)responses.Enqueue(e.Data);};proc.BeginOutputReadLine();
    bool pending=!silent,waiting=false,stopping=false;
    Action open=()=>{pending=true;};
    var menu=new ContextMenuStrip{RightToLeft=RightToLeft.Yes};
    menu.Items.Add("فتح لوحة التحكم",null,delegate{open();});
    var startup=new ToolStripMenuItem("التشغيل عند دخول ويندوز"){Checked=Registry.GetValue(@"HKEY_CURRENT_USER\"+RunKey,Name,null)!=null,CheckOnClick=true};
    startup.Click+=delegate{AutoStart(startup.Checked);};menu.Items.Add(startup);
 
    menu.Items.Add("نسخ كلمة مرور الحساب التلقائي",null,delegate{
      var p=Secret(false);if(p==""){Alert("استخدم حسابك السابق لتسجيل الدخول.");return;}
      if(MessageBox.Show("نسخ كلمة المرور الأولية للمستخدم admin إلى الحافظة؟",Name,MessageBoxButtons.YesNo)==DialogResult.Yes)Clipboard.SetText(p);
    });
    menu.Items.Add("إيقاف البرنامج",null,delegate{
     if(MessageBox.Show("ستتوقف المهام المجدولة إلى أن تعيد فتح البرنامج. هل تريد المتابعة؟",Name,MessageBoxButtons.YesNo)!=DialogResult.Yes)return;
     stopping=true;menu.Enabled=false;if(!proc.HasExited)proc.StandardInput.WriteLine("STOP");
    });
    tray.ContextMenuStrip=menu;tray.DoubleClick+=delegate{open();};
    timer.Tick+=delegate{
     if(proc.HasExited){timer.Stop();tray.Visible=false;if(!stopping)Alert("تعذر تشغيل البرنامج. أغلق أي نسخة أخرى تستخدم المنفذ 6369 ثم افتح الاختصار مجددًا.");Application.ExitThread();return;}
     if(stopping)return;
     if(ev.WaitOne(0))pending=true;
     string msg;
     while(responses.TryDequeue(out msg)){
      if(msg=="READY NEW"||msg=="READY EXISTING")ready=msg;
      if(waiting&&(msg=="OPEN"||msg.StartsWith("OPEN "))){
       waiting=false;Process.Start(new ProcessStartInfo(Home+(msg.Length>5?"#desktop="+msg.Substring(5):"")){UseShellExecute=true});
      }
     }
     if(ready!=null&&pending&&!waiting){
      pending=false;string p="";
      try{p=Secret(ready=="READY NEW");}catch(CryptographicException){Alert("تعذر فتح بيانات الدخول المحمية. استخدم حسابك لتسجيل الدخول.");}
      if(p.Length==0)Process.Start(new ProcessStartInfo(Home){UseShellExecute=true});
      else{waiting=true;proc.StandardInput.WriteLine("OPEN "+p);}
     }
    };
    timer.Start();Application.Run();tray.Visible=false;
   }
  }
 }
 [STAThread] static void Main(string[] args){
  Application.EnableVisualStyles();Application.SetCompatibleTextRenderingDefault(true);
  try{
#if SETUP
   Setup();
#else
   if(args.Contains("--uninstall"))Uninstall();else Launch(args.Contains("--background"));
#endif
  }catch(Exception ex){Alert(ex.Message);}
 }
}
