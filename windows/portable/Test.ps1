param([string]$Zip,[string]$Flavor)
$ErrorActionPreference='Stop'
$dest=Join-Path (Split-Path -Parent $Zip) ("qa "+[guid]::NewGuid().ToString('N').Substring(0,6))
Add-Type -AssemblyName System.IO.Compression.FileSystem
[IO.Compression.ZipFile]::ExtractToDirectory($Zip,$dest)
$app=(Get-ChildItem -LiteralPath $dest -Directory | Select-Object -First 1).FullName
if((Test-Path "$app\Profile") -or !(Test-Path "$app\DumpCat.exe") -or (Test-Path "$app\Setup*.exe")){throw 'Invalid portable payload'}
$compiler=Join-Path $env:WINDIR 'Microsoft.NET\Framework64\v4.0.30319\csc.exe'
& $compiler /nologo /codepage:65001 /platform:x64 "/r:$app\Microsoft.Web.WebView2.Core.dll" "/r:$app\Microsoft.Web.WebView2.WinForms.dll" "/out:$app\Verify.exe" "$PSScriptRoot\Smoke.cs"
if($LASTEXITCODE){throw 'Smoke test compilation failed'}
foreach ($i in 1,2){
 & "$app\Verify.exe" $Flavor
 if($LASTEXITCODE){throw "Portable test failed $LASTEXITCODE"}
}
