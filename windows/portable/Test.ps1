param([string]$Zip,[string]$Flavor)
$ErrorActionPreference='Stop'
$dest=Join-Path (Split-Path -Parent $Zip) ("qa "+[guid]::NewGuid().ToString('N').Substring(0,6))
Add-Type -AssemblyName System.IO.Compression.FileSystem
[IO.Compression.ZipFile]::ExtractToDirectory($Zip,$dest)
$app=(Get-ChildItem -LiteralPath $dest -Directory | Select-Object -First 1).FullName
if((Test-Path "$app\Profile") -or !(Test-Path "$app\DumpCat.exe") -or (Test-Path "$app\Setup*.exe")){throw 'Invalid portable payload'}
if((Test-Path "$app\WebView2\msedgewebview2.exe") -ne ($Flavor -eq 'full')){throw 'Wrong archive runtime'}
if (Test-Path "$(Split-Path -Parent $Zip)\payload") {
foreach ($file in '7za.exe','7zip-license.txt','syncthing.exe','syncthing-notices.txt','DumpCat-Arabic.exe') {
 if ((Get-FileHash -LiteralPath "$app\Engine\$file").Hash -ne (Get-FileHash -LiteralPath "$(Split-Path -Parent $Zip)\payload\$file").Hash) { throw "Portable engine mismatch $file" }
}
}
$compiler=Join-Path $env:WINDIR 'Microsoft.NET\Framework64\v4.0.30319\csc.exe'
& $compiler /nologo /codepage:65001 /platform:x64 /r:Microsoft.CSharp.dll "/r:$app\Microsoft.Web.WebView2.Core.dll" "/r:$app\Microsoft.Web.WebView2.WinForms.dll" "/out:$app\Verify.exe" "$PSScriptRoot\Smoke.cs"
if($LASTEXITCODE){throw 'Smoke test compilation failed'}
foreach ($i in 1,2,3){
 & "$app\Verify.exe" $Flavor $i
 if($LASTEXITCODE){throw "Portable test failed $LASTEXITCODE"}
 if($i -eq 1 -and $env:DUMPCAT_QA_SQL -eq 'yes'){
  @"
import sqlite3,sys,pathlib
db=sqlite3.connect(sys.argv[1])
closed=int(pathlib.Path(sys.argv[2]).read_text())
runs=db.execute("SELECT started_at, [trigger], triggered_by, status, verify_status, method, size_bytes, error, verify_msg FROM runs").fetchall()
print('SQL results:',runs)
if not any(r[0]>closed and r[1:6]==('schedule','scheduler','success','ok','mssql_native') and r[6]>0 for r in runs):
    raise SystemExit("No verified SQL Server backup started after the UI closed")
print("PASS",sys.argv[3],"SQL Server scheduled and verified after UI close")
"@ | python - "$app\Profile\data\dumpcat.db" "$app\closed.time" $Flavor
  if($LASTEXITCODE){throw 'Background schedule check failed'}
 }
}

if($Flavor -eq 'lite'){
 # Use an independent profile with no SQL jobs. Simulate an unplanned engine exit.
 $scratch=Join-Path $dest 'lifecycle'
 [IO.Compression.ZipFile]::ExtractToDirectory($Zip,$scratch)
 $root=(Get-ChildItem $scratch -Directory | Select-Object -First 1).FullName
 $enginePath=Join-Path $root 'Engine\DumpCat-Arabic.exe'
 $sid=[Security.Principal.WindowsIdentity]::GetCurrent().User.Value
 $signal="Local\DumpCatPortable-"+[Convert]::ToHexString([System.Security.Cryptography.SHA256]::HashData([Text.Encoding]::UTF8.GetBytes("$sid|"+$root.ToUpperInvariant())))
 function Find-TestEngine([int]$oldId){
  for($k=0;$k -lt 55;$k++){
   $child=Get-Process -Name DumpCat-Arabic -ErrorAction SilentlyContinue | Where-Object { $_.Path -eq $enginePath -and $_.Id -ne $oldId }
   if($child){return $child}
   Start-Sleep -Milliseconds 500
  }
  throw 'Test engine not found'
 }
 $launcher=Start-Process -FilePath "$root\DumpCat.exe" -WorkingDirectory $root -ArgumentList '--background' -PassThru -WindowStyle Hidden
 try{
  $first=Find-TestEngine 0
  Start-Sleep -Seconds 4
  if($first.Path -ne $enginePath -or $first.HasExited){throw 'Wrong test engine'}
  $first.Kill()
  $second=Find-TestEngine $first.Id
  Start-Sleep -Seconds 3
  if($second.HasExited -or $launcher.HasExited){throw 'Recovery failed'}
 }finally{
  if(!$launcher.HasExited){
   $stop=[Threading.EventWaitHandle]::OpenExisting("$signal-update")
   [void]$stop.Set()
   $stop.Dispose()
   if(!$launcher.WaitForExit(25000)){throw 'Graceful shutdown failed'}
  }
 }
 if(!$second.WaitForExit(8000)){throw 'Engine remained'}
 Write-Output 'PASS engine restarted on failure and stayed stopped on deliberate exit'
 $flags=[Reflection.BindingFlags]'Static,NonPublic'
 $desktop=[Reflection.Assembly]::LoadFrom("$app\DumpCat.exe").GetType('Desktop')
 $helper=[Reflection.Assembly]::LoadFile("$app\PortableUpdate.exe").GetType('Desktop')
 $stage=$desktop.GetMethod('StageZip',$flags)
 $swap=$helper.GetMethod('Swap',$flags)
 $work=New-Item -ItemType Directory -Path "$root\Profile\swap-qa"
 $db="$root\Profile\data\dumpcat.db"
 $before=(Get-FileHash $db).Hash
 $file="$root\README.ar.txt"
 $original=(Get-FileHash $file).Hash
 Add-Content $file 'test previous'
 $previous=(Get-FileHash $file).Hash
 $reject=$false
 try{$stage.Invoke($null,@($Zip,'sha256:incorrect',$work.FullName,$false))}catch{if($_.Exception.GetBaseException().Message -eq 'SHA-256'){$reject=$true}else{throw}}
 if(!$reject){throw 'Bad package accepted'}
 $digest='sha256:'+(Get-FileHash $Zip).Hash.ToLowerInvariant()
 $stage.Invoke($null,@($Zip,$digest,$work.FullName,$false))
 $back="$root\Profile\Previous"
 $swap.Invoke($null,@($root,"$work\payload",$back))
 if((Get-FileHash $file).Hash -ne $original){throw 'Failed to update'}
 $swap.Invoke($null,@($root,$back,$back))
 if((Get-FileHash $file).Hash -ne $previous -or (Get-FileHash $db).Hash -ne $before){throw 'Rollback or data preservation failed'}
 Write-Output 'PASS invalid hash rejected, update installed, rollback restored previous version and database retained'
}
