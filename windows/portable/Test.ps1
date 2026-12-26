param([string]$Zip,[string]$Flavor)
$ErrorActionPreference='Stop'
$dest=Join-Path (Split-Path -Parent $Zip) ("qa "+[guid]::NewGuid().ToString('N').Substring(0,6))
Add-Type -AssemblyName System.IO.Compression.FileSystem
[IO.Compression.ZipFile]::ExtractToDirectory($Zip,$dest)
$app=(Get-ChildItem -LiteralPath $dest -Directory | Select-Object -First 1).FullName
if((Test-Path "$app\Profile") -or !(Test-Path "$app\DumpCat.exe") -or (Test-Path "$app\Setup*.exe")){throw 'Invalid portable payload'}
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
