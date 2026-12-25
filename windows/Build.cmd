@echo off
setlocal
cd /d "%~dp0"
set "CSC=%WINDIR%\Microsoft.NET\Framework64\v4.0.30319\csc.exe"
if not exist dist mkdir dist
if /I not "%~1"=="--prepared" (
 pushd ..
 go build -mod=vendor -trimpath -ldflags "-s -w" -o windows\dist\DumpCat-Arabic.exe ./cmd/dumpcat || exit /b 1
 popd
)
"%CSC%" /nologo /target:winexe /platform:x64 /optimize+ /win32icon:orax.ico /r:System.Security.dll /r:Microsoft.CSharp.dll /out:dist\DumpCat.exe Desktop.cs || exit /b 1
node pack.cjs || exit /b 1
"%CSC%" /nologo /target:winexe /define:SETUP /platform:x64 /optimize+ /win32icon:orax.ico /r:System.Security.dll /r:Microsoft.CSharp.dll /resource:..\internal\notify\logo.png,logo.png /resource:..\web\assets\fonts\SAHazm-Regular.ttf,Regular.ttf /resource:..\web\assets\fonts\SAHazm-Bold.ttf,Bold.ttf @dist\resources.rsp /out:dist\Setup.exe Desktop.cs || exit /b 1
