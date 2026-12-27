using System;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Net;
using System.Text;
using System.Threading;
using System.Drawing;
using System.Runtime.InteropServices;
using System.Windows.Forms;
using System.Security.Cryptography;
using System.Web.Script.Serialization;
using Microsoft.Win32;

// Development builds can use a newer catalog than the latest public release.
// Only canonical stable versions may query, install or repair from GitHub.
static class ReleasePolicy {
 const string Repository="Mohammedorax/OraxBAK";
 static bool Stable(string value,out Version parsed){
  return Version.TryParse(value,out parsed)&&parsed.Build>=0&&parsed.Revision<0&&parsed.ToString()==value;
 }
 public static string Endpoint(string installed,bool repair){
  Version current;
  if(!Stable(installed,out current))return null;
  return "https://api.github.com/repos/"+Repository+"/releases/"+(repair?"tags/v"+installed:"latest");
 }
 public static bool Allows(string installed,string tag,bool repair){
  Version current,latest;
  if(!Stable(installed,out current))return false;
  if(String.IsNullOrEmpty(tag)||tag[0]!='v'||!Stable(tag.Substring(1),out latest))throw new InvalidDataException("Invalid release tag");
  if(repair&&latest!=current)throw new InvalidDataException("Unexpected repair version");
  return repair||latest>current;
 }
 public static Uri Download(string tag,string asset){
  return new Uri("https://github.com/"+Repository+"/releases/download/"+tag+"/"+asset);
 }
}

static partial class Desktop {
 static string PinFile {get{return Path.Combine(Root,"lock.bin");}}
 static string Previous;
 static string Repair;
 static bool Switched;
 static string ReadPrevious(){
  try{
   var path=Registry.GetValue(@"HKEY_CURRENT_USER\"+UninstallKey,"InstallLocation","") as string;
   if(!String.IsNullOrEmpty(path)&&String.Equals(Path.GetDirectoryName(path),Path.Combine(Root,"app"),StringComparison.OrdinalIgnoreCase)&&File.Exists(Path.Combine(path,"DumpCat.exe")))return path;
  }catch(Exception e){Log("previous",e);}
  return null;
 }
 static void Revert(){
  if(!Switched||Running(false)||InstalledProcesses("DumpCat-Arabic").Length!=0)return;
  if(Managed&&Elevated){
   if(ServiceBin!=null){Control("config "+Svc+" binPath= "+ServiceArgs(ServiceBin));File.WriteAllText(Path.Combine(SvcRoot,"current.txt"),ServiceBin);}
   using(var sc=new System.ServiceProcess.ServiceController(Svc)){if(sc.Status==System.ServiceProcess.ServiceControllerStatus.Stopped)sc.Start();}
  }
  if(Repair!=null&&Directory.Exists(Repair)){
   if(Directory.Exists(Bin))MovePayload(Bin,Bin+".failed-"+Guid.NewGuid().ToString("N"));
   MovePayload(Repair,Bin);
  }
  if(Previous!=null&&File.Exists(Path.Combine(Previous,"DumpCat.exe"))){
   Process.Start(Path.Combine(Previous,"DumpCat.exe"));
   Alert("تعذّر تشغيل التحديث. أُعيد فتح الإصدار السابق.");
  }
 }
 static void CleanVersions(){
  try{
   foreach(string d in Directory.GetDirectories(Path.Combine(Root,"app"))){
    if(d==Bin||d==Previous)continue;
    if(!System.Text.RegularExpressions.Regex.IsMatch(Path.GetFileName(d),@"^\d+\.\d+\.\d+(-ar\.\d+)?(\.repair-[a-f0-9]{32})?$"))continue;
    if((File.GetAttributes(d)&FileAttributes.ReparsePoint)!=0)continue;
    RemoveBinaries(d);
   }
  }catch(Exception ex){Log("cleanup",ex);}
 }
 static void RemoveBinaries(string d){
  foreach(var name in new[]{"DumpCat.exe","DumpCat-Arabic.exe","syncthing.exe","syncthing-notices.txt","7za.exe","7zip-license.txt","Microsoft.Web.WebView2.Core.dll","Microsoft.Web.WebView2.WinForms.dll","WebView2Loader.dll","LICENSE","NOTICE","THIRD_PARTY_NOTICES.md","README.ar.md"}){
   var p=Path.Combine(d,name);
   if(!String.Equals(p,Application.ExecutablePath,StringComparison.OrdinalIgnoreCase))File.Delete(p);
  }
  if(!Directory.EnumerateFileSystemEntries(d).Any())Directory.Delete(d);
 }
#if !SETUP
 static int failures;
 static DateTime retryAt;
 static string Prompt(string prompt){
  using(var f=new Form{Text=Name,RightToLeft=RightToLeft.Yes,StartPosition=FormStartPosition.CenterScreen,MaximizeBox=false,MinimizeBox=false,FormBorderStyle=FormBorderStyle.FixedDialog,ClientSize=new Size(440,154),Font=new Font("Segoe UI",11)}){
   var field=new TextBox{UseSystemPasswordChar=true,Bounds=new Rectangle(20,58,400,32),MaxLength=128};
   var ok=new Button{Text="تأكيد",Bounds=new Rectangle(220,100,200,36),DialogResult=DialogResult.OK};
   var cancel=new Button{Text="إلغاء",Bounds=new Rectangle(20,100,180,36),DialogResult=DialogResult.Cancel};
   f.Controls.AddRange(new Control[]{new Label{Text=prompt,Bounds=new Rectangle(20,5,400,51)},field,ok,cancel});
   f.AcceptButton=ok;f.CancelButton=cancel;
   return f.ShowDialog()==DialogResult.OK?field.Text:null;
  }
 }
 static bool Unlock(){
  if(!File.Exists(PinFile))return true;
  if(DateTime.UtcNow<retryAt){Alert("انتظر دقيقة قبل المحاولة من جديد.");return false;}
  string pin=Prompt("أدخل رمز قفل التطبيق");if(pin==null)return false;
  try{
   byte[] input=ProtectedData.Unprotect(File.ReadAllBytes(PinFile),Encoding.UTF8.GetBytes(pin),DataProtectionScope.CurrentUser);
   if(input.Length==32){failures=0;return true;}
  }catch(CryptographicException){}
  if(++failures>=5){failures=0;retryAt=DateTime.UtcNow.AddMinutes(1);}
  Alert("تعذّر فتح القفل.");return false;
 }
 static void ChangePin(){
  if(!Unlock())return;
  string pin=Prompt("رمز جديد من 6 أرقام على الأقل. اتركه فارغًا لإلغاء القفل.");
  if(pin==null)return;
  if(pin==""){File.Delete(PinFile);return;}
  if(pin.Length<6||!pin.All(char.IsDigit)||pin!=Prompt("أعد إدخال الرمز")){Alert("تحقق من الرمز وتطابقه.");return;}
  byte[] random=new byte[32];using(var rng=RandomNumberGenerator.Create())rng.GetBytes(random);
  File.WriteAllBytes(PinFile,ProtectedData.Protect(random,Encoding.UTF8.GetBytes(pin),DataProtectionScope.CurrentUser));
  Alert("تم تفعيل قفل النافذة عند إعادة فتحها.");
 }
 static string PendingImport;
 static void Transfer(bool import, Process server){
  if(import&&Managed){Alert("عطّل وضع الخدمة قبل الاستيراد بتشغيل المثبّت مع --no-service.");return;}
  if(!Unlock())return;
  using(FileDialog pick=import?(FileDialog)new OpenFileDialog():new SaveFileDialog{FileName="DumpCat-"+DateTime.Now.ToString("yyyyMMdd-HHmmss")+".dcpack",OverwritePrompt=true}){
   pick.Filter="DumpCat |*.dcpack";if(pick.ShowDialog()!=DialogResult.OK)return;
   if(!import&&File.Exists(pick.FileName)){Alert("اختر اسم ملف جديدًا.");return;}
   if(import&&MessageBox.Show("هل تثق بمصدر الحزمة وتريد استبدال الإعدادات والحسابات؟ ستُحفظ البيانات الحالية في مجلد منفصل. لا تُنقل ملفات النسخ نفسها.",Name,MessageBoxButtons.YesNo)!=DialogResult.Yes)return;
   string pass=Prompt("كلمة مرور حزمة الإعدادات المشفرة، 12 حرفًا على الأقل");
   if(pass==null)return;
   if(pass.Trim().Length<12||(!import&&pass!=Prompt("أعد كتابة كلمة مرور الحزمة"))){Alert("تحقق من طول كلمة المرور وتطابقها.");return;}
   var dir=import?Path.Combine(Root,"import-"+Guid.NewGuid().ToString("N")):Data;
   var si=new ProcessStartInfo(Path.Combine(Bin,"DumpCat-Arabic.exe"),"desktop-config "+(import?"import ":"export ")+Quote(dir)+" "+Quote(pick.FileName)){
    CreateNoWindow=true,UseShellExecute=false,RedirectStandardInput=true,RedirectStandardOutput=true
   };
   using(var p=Process.Start(si)){
    byte[] bytes=new UTF8Encoding(false).GetBytes(pass+"\n"+(import?"":Secret(false))+"\n");
    p.StandardInput.BaseStream.Write(bytes,0,bytes.Length);p.StandardInput.BaseStream.Close();
    string login=p.StandardOutput.ReadLine();
    p.WaitForExit();
    if(p.ExitCode!=0){Alert("تعذّرت العملية. تحقق من الملف وكلمة المرور والمساحة المتاحة.");return;}
    if(!import){Alert("حُفظت الإعدادات والحسابات والمفاتيح في حزمة مشفرة. احتفظ بها في مكان آمن.");return;}
    if(!String.IsNullOrEmpty(login)){
     var secret=Convert.FromBase64String(login);if(secret.Length!=32)throw new InvalidDataException();
     File.WriteAllBytes(Path.Combine(dir,"login.bin"),ProtectedData.Protect(secret,null,DataProtectionScope.CurrentUser));
    }
    PendingImport=dir;server.StandardInput.WriteLine("UPDATE");
   }
  }
 }
 static void ApplyImport(){
  string old=Path.Combine(Root,"before-import-"+Guid.NewGuid().ToString("N"));
  Directory.Move(Data,old);
  try{
   if(File.Exists(Key))File.Move(Key,Path.Combine(old,"login.previous"));
   Directory.Move(PendingImport,Data);
   if(File.Exists(Path.Combine(Data,"login.bin")))File.Move(Path.Combine(Data,"login.bin"),Key);
  }catch{
   if(Directory.Exists(Data))Directory.Move(Data,PendingImport);
   Directory.Move(old,Data);
   if(File.Exists(Path.Combine(Data,"login.previous")))File.Move(Path.Combine(Data,"login.previous"),Key);
   throw;
  }
  Alert("تم الاستيراد. أعد فتح البرنامج من الاختصار. المجلد السابق محفوظ في "+old);
 }

 static bool updating;
 // Inherited COM methods precede the two progress methods in ITaskbarList3.
 [ComImport,Guid("EA1AFB91-9E28-4B86-90E9-9E9F8A5EEFAF"),InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
 interface TaskbarList {
  void HrInit(); void AddTab(IntPtr h); void DeleteTab(IntPtr h); void ActivateTab(IntPtr h);
  void SetActiveAlt(IntPtr h); void MarkFullscreenWindow(IntPtr h,[MarshalAs(UnmanagedType.Bool)]bool full);
  void SetProgressValue(IntPtr h,ulong current,ulong maximum);
  void SetProgressState(IntPtr h,uint state);
 }
 static TaskbarList taskbar;
 static void WindowProgress(int percent){
  if(window==null||window.IsDisposed||!window.IsHandleCreated)return;
  try{
   if(taskbar==null){
    if(percent<0)return;
    taskbar=(TaskbarList)Activator.CreateInstance(Type.GetTypeFromCLSID(new Guid("56FDF344-FD6D-11D0-958A-006097C9A090")));
    taskbar.HrInit();
   }
   taskbar.SetProgressState(window.Handle,percent<0?0u:percent==0?1u:2u);
   if(percent>0)taskbar.SetProgressValue(window.Handle,(ulong)Math.Min(100,percent),100);
  }catch(COMException){taskbar=null;}
  catch(InvalidCastException){taskbar=null;}
 }
 static async void CheckRelease(bool manual,bool repair=false){
  string endpoint=ReleasePolicy.Endpoint(Version,repair);
  if(endpoint==null||updating||(!manual&&File.Exists(PinFile)))return;
  updating=true;
  try{
   ServicePointManager.SecurityProtocol|=SecurityProtocolType.Tls12;
   using(var client=new WebClient()){
    client.Headers[HttpRequestHeader.UserAgent]="DumpCat-Windows";
    client.Encoding=Encoding.UTF8;
    var json=await client.DownloadStringTaskAsync(new Uri(endpoint));
    dynamic release=new JavaScriptSerializer().DeserializeObject(json);
    string tag=release["tag_name"];
    if(!ReleasePolicy.Allows(Version,tag,repair)){
     if(manual)Alert("أنت تستخدم أحدث إصدار متاح.");return;
    }
    string notes=release["body"]??"";
    var question=repair?"إعادة تنزيل المثبّت الخفيف للإصدار "+Version+" وإصلاح ملفات البرنامج مع الاحتفاظ بالإعدادات؟":tag+"\n"+notes.Substring(0,Math.Min(650,notes.Length))+"\nتنزيل التحديث وتثبيته؟";
    if(MessageBox.Show(question,Name,MessageBoxButtons.YesNo)!=DialogResult.Yes)return;
    string asset="Setup-Lite.exe";
    foreach(dynamic entry in release["assets"]){
     if(entry["name"]!=asset)continue;
     string expected=entry["digest"];
     var file=Path.Combine(Path.GetTempPath(),"DumpCat-"+Guid.NewGuid().ToString("N")+".exe");
     await client.DownloadFileTaskAsync(ReleasePolicy.Download(tag,asset),file);
     using(var guard=File.OpenRead(file))
     using(var sha=SHA256.Create()){
      var actual="sha256:"+BitConverter.ToString(sha.ComputeHash(guard)).Replace("-","").ToLowerInvariant();
      if(actual!=expected)throw new InvalidDataException();
      Process.Start(new ProcessStartInfo(file){UseShellExecute=false});
     }
     return;
    }
    throw new FileNotFoundException();
   }
  }catch(Exception e){Log("release",e);if(manual)Alert("تعذّر التحقق من التحديث أو بصمة الملف.");}
  finally{updating=false;}
 }
 static void Safe(Action action){
  try{action();}catch(Exception ex){Log("menu",ex);Alert("تعذّر إتمام العملية. راجع سجل التشخيص.");}
 }
 static void AddTools(ContextMenuStrip menu,Process p){
  menu.Items.Add("نسخ المهام المفعّلة الآن",null,delegate{Safe(()=>{if(Unlock()&&MessageBox.Show("بدء نسخة كاملة لكل مهمة مفعّلة؟",Name,MessageBoxButtons.YesNo)==DialogResult.Yes)p.StandardInput.WriteLine("BACKUP");});});
  menu.Items.Add("تصدير الإعدادات المشفرة",null,delegate{Safe(()=>Transfer(false,p));});
  menu.Items.Add("استيراد الإعدادات",null,delegate{Safe(()=>Transfer(true,p));});
  menu.Items.Add("إعداد قفل PIN",null,delegate{Safe(ChangePin);});
  menu.Items.Add("قفل النافذة",null,delegate{if(File.Exists(PinFile)){if(window!=null)window.Close();}else ChangePin();});
#if PORTABLE
  PortableUpdates(menu,p);
#else
  if(ReleasePolicy.Endpoint(Version,false)==null){
   menu.Items.Add("نسخة تطوير · التحديث والإصلاح عبر الإنترنت معطّلان").Enabled=false;
  }else{
  menu.Items.Add("التحقق من التحديثات",null,delegate{if(Unlock())CheckRelease(true);});
  menu.Items.Add("إصلاح ملفات البرنامج",null,delegate{if(Unlock())CheckRelease(true,true);});
  var auto=new ToolStripMenuItem("فحص التحديثات عند بدء التشغيل"){Checked=File.Exists(Path.Combine(Root,"updates.on")),CheckOnClick=true};
  auto.Click+=delegate{Safe(()=>{string path=Path.Combine(Root,"updates.on");if(auto.Checked)File.WriteAllText(path,"1");else File.Delete(path);});};
  menu.Items.Add(auto);
  if(auto.Checked)CheckRelease(false);
  }
#endif
  menu.Items.Add("سجل التشخيص",null,delegate{Safe(()=>{string path=Path.Combine(Root,"desktop.log");if(!File.Exists(path))Alert("لم تُسجّل أخطاء.");else Process.Start("notepad.exe",Quote(path));});});
 }
#endif
}
