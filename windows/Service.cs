using System;
using System.Diagnostics;
using System.IO;
using System.IO.Pipes;
using System.Linq;
using System.Security.AccessControl;
using System.Security.Principal;
using System.ServiceProcess;
using System.Text;
using System.Threading;
using Microsoft.Win32;

static partial class Desktop {
 const string Svc="DumpCatArabicEngine";
 static string SvcRoot {get{return Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.ProgramFiles),Svc);}}
 static string SvcOwner {get{return Path.Combine(SvcRoot,"owner.txt");}}
 static string Sid {get{return WindowsIdentity.GetCurrent().User.Value;}}
#if PORTABLE
 static bool Managed {get{return false;}}
#else
 static bool Managed {get{return File.Exists(SvcOwner)&&File.ReadAllText(SvcOwner)==Sid;}}
#endif
 static bool Elevated {get{return new WindowsPrincipal(WindowsIdentity.GetCurrent()).IsInRole(WindowsBuiltInRole.Administrator);}}
 static bool EnableService,DisableService;
 static string ServiceBin;
 static void Control(string args){
  using(var p=Process.Start(new ProcessStartInfo(Path.Combine(Environment.SystemDirectory,"sc.exe"),args){UseShellExecute=false,CreateNoWindow=true})){
   if(!p.WaitForExit(30000)||p.ExitCode!=0)throw new Exception("تعذّر إعداد خدمة ويندوز. تحقق من صلاحيات المسؤول.");
  }
 }
 static void StopService(){
  using(var svc=new ServiceController(Svc)){
   if(svc.Status!=ServiceControllerStatus.Stopped){
    svc.Stop();svc.WaitForStatus(ServiceControllerStatus.Stopped,TimeSpan.FromSeconds(65));
   }
  }
 }
 static string ServiceArgs(string folder){
  string command=Quote(Path.Combine(folder,"DumpCat.exe"))+" --engine-service "+Quote(Root)+" "+Sid;
  return Quote(command.Replace("\"","\\\""));
 }
 static void ConfigureService(){
  if(!EnableService&&!DisableService&&!Managed)return;
  if(!Elevated)throw new Exception("أعد تشغيل المثبّت كمسؤول لتحديث خدمة ويندوز.");
  if(DisableService){
   if(Managed){Control("delete "+Svc);File.Delete(SvcOwner);}
   return;
  }
  bool installed=Managed;
  if(File.Exists(SvcOwner)&&!installed)throw new Exception("الخدمة تخص مستخدم ويندوز آخر.");
  Directory.CreateDirectory(SvcRoot);
  var path=Path.Combine(SvcRoot,Version);
  if(installed)ServiceBin=File.ReadAllText(Path.Combine(SvcRoot,"current.txt"));
  Extract(path);
  if(!installed){
   Control("create "+Svc+" binPath= "+ServiceArgs(path)+" start= auto obj= "+Quote(@"NT SERVICE\"+Svc));
  }else Control("config "+Svc+" binPath= "+ServiceArgs(path));
  try{
   Control("failure "+Svc+" reset= 86400 actions= restart/5000/restart/15000/restart/300000");
   var acl=Directory.GetAccessControl(Data);
   acl.AddAccessRule(new FileSystemAccessRule(new NTAccount(@"NT SERVICE\"+Svc),FileSystemRights.Modify,InheritanceFlags.ContainerInherit|InheritanceFlags.ObjectInherit,PropagationFlags.None,AccessControlType.Allow));
   Directory.SetAccessControl(Data,acl);
   File.WriteAllText(SvcOwner,Sid);
   File.WriteAllText(Path.Combine(SvcRoot,"current.txt"),path);
   using(var service=new ServiceController(Svc)){
    service.Start();service.WaitForStatus(ServiceControllerStatus.Running,TimeSpan.FromSeconds(30));
   }
  }catch{
   if(!installed){Control("delete "+Svc);if(File.Exists(SvcOwner))File.Delete(SvcOwner);}
   throw;
  }
 }
#if !SETUP
 class Host:ServiceBase {
  Process backend;
  string owner;
  public Host(string who){ServiceName=Svc;owner=who;CanShutdown=true;AutoLog=false;}
  protected override void OnStart(string[] args){
   backend=Engine(Path.GetDirectoryName(System.Reflection.Assembly.GetExecutingAssembly().Location),Path.Combine(Data,"service.env"));
   backend.ErrorDataReceived+=delegate{};backend.BeginErrorReadLine();
   backend.Exited+=delegate{if(!closing)Environment.Exit(1);};
   backend.EnableRaisingEvents=true;
   new Thread(Serve){IsBackground=true}.Start();
  }
  volatile bool closing;
  void Serve(){
   var port=backend.StandardOutput.ReadLine();
   var ready=backend.StandardOutput.ReadLine();
   if(port==null||!port.StartsWith("PORT ")||ready==null||!ready.StartsWith("READY "))return;
   while(!closing){
    try{
     var sec=new PipeSecurity();
     sec.AddAccessRule(new PipeAccessRule(new SecurityIdentifier(owner),PipeAccessRights.ReadWrite|PipeAccessRights.ReadPermissions,AccessControlType.Allow));
     sec.AddAccessRule(new PipeAccessRule(WindowsIdentity.GetCurrent().User,PipeAccessRights.FullControl,AccessControlType.Allow));
     using(var pipe=new NamedPipeServerStream(Svc+"-"+owner,PipeDirection.InOut,1,PipeTransmissionMode.Byte,PipeOptions.None,4096,4096,sec)){
      pipe.WaitForConnection();
      using(var reader=new StreamReader(pipe))
      using(var writer=new StreamWriter(pipe,new UTF8Encoding(false)){AutoFlush=true}){
       writer.WriteLine(port);writer.WriteLine(ready);
       string line;
       while((line=reader.ReadLine())!=null){
        if(line=="STOP"||line=="UPDATE"){writer.WriteLine("STOPPING");break;}
        if(line!="STATUS"&&line!="BACKUP"&&!line.StartsWith("OPEN "))continue;
        backend.StandardInput.WriteLine(line);
        string reply=backend.StandardOutput.ReadLine();
        if(reply==null)return;writer.WriteLine(reply);
       }
      }
     }
    }catch(IOException){Thread.Sleep(200);}
   }
  }
  protected override void OnStop(){
   closing=true;
   RequestAdditionalTime(55000);
   if(!backend.HasExited){backend.StandardInput.WriteLine("STOP");backend.WaitForExit(50000);}
  }
  protected override void OnShutdown(){OnStop();}
 }
 static void Relay(){
  using(var pipe=new NamedPipeClientStream(".",Svc+"-"+Sid,PipeAccessRights.ReadWrite|PipeAccessRights.ReadPermissions,PipeOptions.None,TokenImpersonationLevel.Identification,HandleInheritability.None)){
   pipe.Connect(30000);
   var expected=new NTAccount(@"NT SERVICE\"+Svc).Translate(typeof(SecurityIdentifier));
   if(!expected.Equals(pipe.GetAccessControl().GetOwner(typeof(SecurityIdentifier))))throw new UnauthorizedAccessException();
   using(var reader=new StreamReader(pipe))
   using(var writer=new StreamWriter(pipe,new UTF8Encoding(false)){AutoFlush=true}){
    Console.WriteLine(reader.ReadLine());Console.WriteLine(reader.ReadLine());
    string line;
    while((line=Console.ReadLine())!=null){
     writer.WriteLine(line);string reply=reader.ReadLine();
     if(reply==null)return;Console.WriteLine(reply);
     if(reply=="STOPPING")return;
    }
   }
  }
 }
#endif
}
