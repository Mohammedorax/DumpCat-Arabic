@echo off
setlocal
cd /d "%~dp0" || exit /b 1
set "PATH=C:\Program Files\Go\bin;%PATH%"
set "GOWORK=off"
set "DUMPCAT_LISTEN=127.0.0.1:6369"
set "DUMPCAT_DATA_DIR=%LOCALAPPDATA%\DumpCat-Arabic\data"
set "DUMPCAT_WEB_DIR="
if /i "%~1"=="--build-only" goto build
if exist "DumpCat-Arabic.exe" goto run
:build
set "GOPROXY=off"
set "GOTOOLCHAIN=local"
set "CGO_ENABLED=0"
echo Building DumpCat from local dependencies...
if not exist "vendor\modules.txt" goto failed
go build -mod=vendor -trimpath -ldflags "-s -w -X main.version=1.9.0-ar.5" -o DumpCat-Arabic.exe ./cmd/dumpcat || goto failed
if /i "%~1"=="--build-only" exit /b 0
:run
echo Starting http://127.0.0.1:6369/
echo Keep this window open. On first launch, use the one-time setup token printed below.
echo Press Ctrl+C to stop DumpCat.
powershell.exe -NoProfile -Command "$ErrorActionPreference='Stop'; $p=Start-Process -FilePath (Resolve-Path '.\DumpCat-Arabic.exe').Path -ArgumentList 'serve' -NoNewWindow -PassThru; try { for($i=0;$i -lt 60 -and !$p.HasExited;$i++){ Start-Sleep -Milliseconds 500; try { $s=Invoke-RestMethod 'http://127.0.0.1:6369/api/auth/status' -TimeoutSec 2; if($null -ne $s.version -and !$p.HasExited){Start-Process 'http://127.0.0.1:6369/'; break} } catch {} }; $p.WaitForExit(); exit $p.ExitCode } finally { if(!$p.HasExited){ Write-Host 'DumpCat is still running. PID' $p.Id } }"
if errorlevel 1 goto failed
exit /b 0
:failed
echo DumpCat could not start. See the error above.
if /i not "%~1"=="--build-only" pause
exit /b 1

