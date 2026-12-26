using System;
using System.IO;
using System.Reflection;
using System.Windows.Forms;
using System.Threading;
using Microsoft.Web.WebView2.WinForms;
class VerifyPortable {
 [STAThread] static int Main(string[] args){
  var folder=AppDomain.CurrentDomain.BaseDirectory;
  string profile=Path.Combine(folder,"Profile");
  string key=Path.Combine(profile,"desktop.bin");
  int pass=int.Parse(args[1]);
  bool sql=Environment.GetEnvironmentVariable("DUMPCAT_QA_SQL")=="yes" && Environment.GetEnvironmentVariable("RUNNER_ENVIRONMENT")=="github-hosted";
  bool restart=File.Exists(key);
  byte[] before=restart?File.ReadAllBytes(key):null;
  var a=Assembly.LoadFrom(Path.Combine(folder,"DumpCat.exe"));
  var t=a.GetType("Desktop");
  var flags=BindingFlags.NonPublic|BindingFlags.Static;
  if((bool)t.GetProperty("Managed",flags).GetValue(null,null))throw new Exception("Unexpected service dependency");
  if((string)t.GetField("Root",flags).GetValue(null)!=profile)throw new Exception("Wrong profile");
  if(!sql)t.GetField("PortableStartupFolder",flags).SetValue(null,Path.Combine(folder,"TestStartup"));
  string linkPath=(string)t.GetProperty("PortableLink",flags).GetValue(null,null);
  string signal=(string)t.GetField("Signal",flags).GetValue(null);
  string[] startup=new string[0];
  if(pass==2){
   if(!File.Exists(linkPath))return 6;
   dynamic shell=Activator.CreateInstance(Type.GetTypeFromProgID("WScript.Shell"));
   dynamic link=shell.CreateShortcut(linkPath);
   if(!String.Equals((string)link.TargetPath,Path.Combine(folder,"DumpCat.exe"),StringComparison.OrdinalIgnoreCase)||
      !String.Equals((string)link.WorkingDirectory,Path.GetDirectoryName((string)link.TargetPath),StringComparison.OrdinalIgnoreCase)||
      link.Arguments!="--background")return 7;
   startup=new string[]{(string)link.Arguments};
  }
  bool opened=pass!=2;
  var timer=new System.Windows.Forms.Timer{Interval=350};
  var watchdog=new System.Threading.Timer(delegate{Console.WriteLine("Window timeout");Environment.Exit(2);},null,105000,-1);
  bool busy=false,ok=false;
  timer.Tick+=async delegate{
   if(busy)return;
   var f=(Form)t.GetField("window",flags).GetValue(null);
   if(!opened){
    if(f!=null)Environment.Exit(8);
    if(t.GetField("Home",flags).GetValue(null)==null)return;
    busy=true;
    await System.Threading.Tasks.Task.Delay(2000);
    if(t.GetField("window",flags).GetValue(null)!=null)Environment.Exit(9);
    Console.WriteLine("PASS "+args[0]+" shortcut target and background startup without a window");
    opened=true;busy=false;
    using(var show=EventWaitHandle.OpenExisting(signal))show.Set();
    return;
   }
   if(f==null||f.IsDisposed||f.Controls.Count==0)return;
   var view=(WebView2)f.Controls[0];
   if(view.CoreWebView2==null)return;
   busy=true;
   string result=await view.ExecuteScriptAsync("!!document.querySelector('.app #sidebar') && !!document.querySelector('#content > *')");
   if(result!="true"){busy=false;return;}
   if(!(bool)t.GetField("portableInitialized",flags).GetValue(null)){busy=false;return;}
   timer.Stop();
   if(!view.Source.IsLoopback||!File.Exists(key)||!File.Exists(Path.Combine(profile,"data","dumpcat.db")))Environment.Exit(3);
   var actual=System.Diagnostics.Process.GetProcessById((int)view.CoreWebView2.BrowserProcessId).MainModule.FileName;
   if(actual.StartsWith(Path.Combine(folder,"WebView2")+"\\",StringComparison.OrdinalIgnoreCase)!=(args[0]=="full"))Environment.Exit(4);
   if(restart&&!System.Linq.Enumerable.SequenceEqual(before,File.ReadAllBytes(key)))Environment.Exit(5);
   Console.WriteLine("PASS "+args[0]+" "+(restart?"restart":"first run")+" authenticated window, isolated profile and correct runtime");
   var item=(ToolStripMenuItem)t.GetField("portableStartup",flags).GetValue(null);
   if(item.Checked!=(pass!=3)||File.Exists(linkPath)!=(pass!=3))Environment.Exit(10);
   if(pass==2){
    item.PerformClick();
    if(File.Exists(linkPath)||item.Checked)Environment.Exit(11);
   }
   if(pass==3)Console.WriteLine("PASS "+args[0]+" startup opt-out retained");
   if(pass==1&&sql){
    string js=@"window.qa='pending';(async()=>{
     const me=await (await fetch('/api/me')).json();
     const post=async(path,body)=>{
      const r=await fetch('/api/'+path,{method:'POST',headers:{'Content-Type':'application/json','X-CSRF-Token':me.csrf},body:JSON.stringify(body)});
      const x=await r.json();if(!r.ok)throw new Error(path+' '+r.status+' '+x.error);return x
     };
     const sv=await post('servers',{name:'Fixture',engine:'mssql',host:'127.0.0.1',port:SQLPORT,username:'@windows',tls_mode:'required',backup_dir:'C:\\DumpCatScheduleQA\\native'});
     const dest=await post('storages',{name:'disk',type:'local',config:{path:'C:\\DumpCatScheduleQA\\FLAVOR'}});
     await post('jobs',{name:'Schedule',server_id:sv.id,method:'mssql_native',db_mode:'include',databases:['DumpCatScheduleQA'],schedule:'@every 15s',compression:'zstd',threads:2,enabled:true,options:{verify_only:true,verify_mode:'all',native_compression:'off'},targets:[{storage_id:dest.id}]});
     window.qa='created';
    })().catch(e=>window.qa=String(e));".Replace("FLAVOR",args[0]).Replace("SQLPORT",int.Parse(Environment.GetEnvironmentVariable("DUMPCAT_QA_PORT")).ToString());
    await view.ExecuteScriptAsync(js);
    string state;
    do{await System.Threading.Tasks.Task.Delay(150);state=await view.ExecuteScriptAsync("window.qa");}while(state=="\"pending\"");
    if(state!="\"created\""){Console.WriteLine("Fixture: "+state);Environment.Exit(12);}
   }
   f.Close();
   if(!f.IsDisposed)Environment.Exit(13);
   if(pass==1){
    File.WriteAllText(Path.Combine(folder,"closed.time"),((long)(DateTime.UtcNow-new DateTime(1970,1,1,0,0,0,DateTimeKind.Utc)).TotalSeconds).ToString());
    await System.Threading.Tasks.Task.Delay(sql?24000:1500);
    Console.WriteLine("PASS "+args[0]+" continued after closing window");
   }
   ok=true;
   using(var close=EventWaitHandle.OpenExisting((string)t.GetField("Signal",flags).GetValue(null)+"-update"))close.Set();
  };
  Application.Idle+=delegate{if(!timer.Enabled&&!ok)timer.Start();};
  a.EntryPoint.Invoke(null,new object[]{startup});
  GC.KeepAlive(watchdog);
  return ok?0:1;
 }
}
