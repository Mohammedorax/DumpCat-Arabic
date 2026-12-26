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
  bool restart=File.Exists(key);
  byte[] before=restart?File.ReadAllBytes(key):null;
  var a=Assembly.LoadFrom(Path.Combine(folder,"DumpCat.exe"));
  var t=a.GetType("Desktop");
  var flags=BindingFlags.NonPublic|BindingFlags.Static;
  if((bool)t.GetProperty("Managed",flags).GetValue(null,null))throw new Exception("Unexpected service dependency");
  if((string)t.GetField("Root",flags).GetValue(null)!=profile)throw new Exception("Wrong profile");
  var timer=new System.Windows.Forms.Timer{Interval=350};
  var watchdog=new System.Threading.Timer(delegate{Console.WriteLine("Window timeout");Environment.Exit(2);},null,50000,-1);
  bool busy=false,ok=false;
  timer.Tick+=async delegate{
   if(busy)return;
   var f=(Form)t.GetField("window",flags).GetValue(null);
   if(f==null||f.IsDisposed||f.Controls.Count==0)return;
   var view=(WebView2)f.Controls[0];
   if(view.CoreWebView2==null)return;
   busy=true;
   string result=await view.ExecuteScriptAsync("!!document.querySelector('.app #sidebar') && !!document.querySelector('#content > *')");
   if(result!="true"){busy=false;return;}
   timer.Stop();
   if(!view.Source.IsLoopback||!File.Exists(key)||!File.Exists(Path.Combine(profile,"data","dumpcat.db")))Environment.Exit(3);
   var actual=System.Diagnostics.Process.GetProcessById((int)view.CoreWebView2.BrowserProcessId).MainModule.FileName;
   if(actual.StartsWith(Path.Combine(folder,"WebView2")+"\\",StringComparison.OrdinalIgnoreCase)!=(args[0]=="full"))Environment.Exit(4);
   if(restart&&!System.Linq.Enumerable.SequenceEqual(before,File.ReadAllBytes(key)))Environment.Exit(5);
   Console.WriteLine("PASS "+args[0]+" "+(restart?"restart":"first run")+" authenticated window, isolated profile and correct runtime");
   ok=true;
   using(var close=EventWaitHandle.OpenExisting((string)t.GetField("Signal",flags).GetValue(null)+"-update"))close.Set();
  };
  Application.Idle+=delegate{if(!timer.Enabled&&!ok)timer.Start();};
  a.EntryPoint.Invoke(null,new object[]{new string[0]});
  GC.KeepAlive(watchdog);
  return ok?0:1;
 }
}
