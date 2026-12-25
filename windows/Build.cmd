@echo off
setlocal
cd /d "%~dp0"
set "CSC=%WINDIR%\Microsoft.NET\Framework64\v4.0.30319\csc.exe"
if not exist dist mkdir dist
if /I not "%~1"=="--prepared" (
 nuget install Microsoft.Web.WebView2 -Version 1.0.2903.40 -OutputDirectory dist\packages -ExcludeVersion -NonInteractive -Source https://api.nuget.org/v3/index.json || exit /b 1
 copy /Y dist\packages\Microsoft.Web.WebView2\lib\net462\Microsoft.Web.WebView2.Core.dll dist\ || exit /b 1
 copy /Y dist\packages\Microsoft.Web.WebView2\lib\net462\Microsoft.Web.WebView2.WinForms.dll dist\ || exit /b 1
 copy /Y dist\packages\Microsoft.Web.WebView2\runtimes\win-x64\native\WebView2Loader.dll dist\ || exit /b 1
)
if /I not "%~1"=="--prepared" (
 pushd ..
 go build -mod=vendor -trimpath -ldflags "-s -w" -o windows\dist\DumpCat-Arabic.exe ./cmd/dumpcat || exit /b 1
 popd
)
"%CSC%" /nologo /target:winexe /platform:x64 /optimize+ /win32icon:orax.ico /r:System.Security.dll /r:Microsoft.CSharp.dll /r:dist\Microsoft.Web.WebView2.Core.dll /r:dist\Microsoft.Web.WebView2.WinForms.dll /out:dist\DumpCat.exe Desktop.cs || exit /b 1
node pack.cjs || exit /b 1
"%CSC%" /nologo /target:winexe /define:SETUP /platform:x64 /optimize+ /win32icon:orax.ico /r:System.Security.dll /r:Microsoft.CSharp.dll /resource:..\internal\notify\logo.png,logo.png @dist\resources.rsp /out:dist\Setup.exe Desktop.cs || exit /b 1
