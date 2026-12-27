@echo off
setlocal
cd /d "%~dp0"
set "CSC=%WINDIR%\Microsoft.NET\Framework64\v4.0.30319\csc.exe"
if not exist dist mkdir dist
pwsh -NoProfile -NonInteractive -File Version.ps1 -Destination dist\BuildVersion.cs || exit /b 1
if not exist dist\7za.exe pwsh -NoProfile -NonInteractive -File Seven.ps1 -Destination dist || exit /b 1
if not exist dist\syncthing.exe pwsh -NoProfile -NonInteractive -File Transport.ps1 -Destination dist || exit /b 1
if /I not "%~1"=="--prepared" if /I not "%~1"=="--lite-prepared" (
 nuget install Microsoft.Web.WebView2 -Version 1.0.2903.40 -OutputDirectory dist\packages -ExcludeVersion -NonInteractive -Source https://api.nuget.org/v3/index.json || exit /b 1
 copy /Y dist\packages\Microsoft.Web.WebView2\lib\net462\Microsoft.Web.WebView2.Core.dll dist\ || exit /b 1
 copy /Y dist\packages\Microsoft.Web.WebView2\lib\net462\Microsoft.Web.WebView2.WinForms.dll dist\ || exit /b 1
 copy /Y dist\packages\Microsoft.Web.WebView2\runtimes\win-x64\native\WebView2Loader.dll dist\ || exit /b 1
)
if /I not "%~1"=="--prepared" if /I not "%~1"=="--lite-prepared" (
 pushd ..
 go build -mod=vendor -trimpath -ldflags "-s -w" -o windows\dist\DumpCat-Arabic.exe ./cmd/dumpcat || exit /b 1
 popd
)
"%CSC%" /nologo /codepage:65001 /target:winexe /platform:x64 /optimize+ /win32icon:orax.ico /r:System.Security.dll /r:Microsoft.CSharp.dll /r:dist\Microsoft.Web.WebView2.Core.dll /r:dist\Microsoft.Web.WebView2.WinForms.dll /out:dist\DumpCat.exe /r:System.Web.Extensions.dll /r:System.ServiceProcess.dll dist\BuildVersion.cs Desktop.cs DesktopTools.cs Service.cs || exit /b 1
pwsh -NoProfile -NonInteractive -File Sign.ps1 dist\DumpCat.exe dist\DumpCat-Arabic.exe || exit /b 1
node pack.cjs || exit /b 1
"%CSC%" /nologo /codepage:65001 /target:winexe /define:SETUP,LITE /platform:x64 /optimize+ /win32icon:orax.ico /r:System.Security.dll /r:Microsoft.CSharp.dll /resource:..\internal\notify\logo.png,logo.png @dist\resources.rsp /out:dist\Setup-Lite.exe /r:System.Web.Extensions.dll /r:System.ServiceProcess.dll dist\BuildVersion.cs Desktop.cs DesktopTools.cs Service.cs || exit /b 1
pwsh -NoProfile -NonInteractive -File Sign.ps1 dist\Setup-Lite.exe || exit /b 1
if /I "%~1"=="--lite-prepared" exit /b 0
if not exist dist\WebView2.x64.exe (
 curl.exe --fail --location --proto "=https" --proto-redir "=https" --retry 3 -o dist\WebView2.tmp "https://go.microsoft.com/fwlink/?linkid=2124701" || exit /b 1
 move /Y dist\WebView2.tmp dist\WebView2.x64.exe || exit /b 1
)
set "PSModulePath="
powershell.exe -NoProfile -NonInteractive -Command "$ErrorActionPreference='Stop'; $f=Get-Item 'dist\WebView2.x64.exe'; $s=Get-AuthenticodeSignature $f.FullName; if($f.Length -lt 50000000 -or $s.Status -ne 'Valid' -or $s.SignerCertificate.GetNameInfo('SimpleName',$false) -ne 'Microsoft Corporation'){throw 'Invalid WebView2 installer'}; Write-Output $f.Length" || exit /b 1
"%CSC%" /nologo /codepage:65001 /target:winexe /define:SETUP /platform:x64 /optimize+ /win32icon:orax.ico /r:System.Security.dll /r:Microsoft.CSharp.dll /resource:..\internal\notify\logo.png,logo.png /resource:dist\WebView2.x64.exe,WebView2.x64.exe @dist\resources.rsp /out:dist\Setup.exe /r:System.Web.Extensions.dll /r:System.ServiceProcess.dll dist\BuildVersion.cs Desktop.cs DesktopTools.cs Service.cs || exit /b 1
pwsh -NoProfile -NonInteractive -File Sign.ps1 dist\Setup.exe || exit /b 1
