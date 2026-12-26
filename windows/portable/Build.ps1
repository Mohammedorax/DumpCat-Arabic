param([Parameter(Mandatory=$true)][string]$Payload,
      [Parameter(Mandatory=$true)][string]$Output,
      [string]$Runtime)
$ErrorActionPreference='Stop'
$windows=Split-Path -Parent $PSScriptRoot
$compiler=Join-Path $env:WINDIR 'Microsoft.NET\Framework64\v4.0.30319\csc.exe'
$Payload=(Resolve-Path -LiteralPath $Payload).Path
$Output=[IO.Path]::GetFullPath($Output)
if(Test-Path -LiteralPath $Output){throw 'Use a new empty destination'}
$folder=New-Item -ItemType Directory -Path $Output
$engine=New-Item -ItemType Directory -Path "$Output\Engine"
Copy-Item -LiteralPath "$Payload\DumpCat-Arabic.exe" -Destination $engine.FullName
foreach($file in 'Microsoft.Web.WebView2.Core.dll','Microsoft.Web.WebView2.WinForms.dll','WebView2Loader.dll','NOTICE','LICENSE','THIRD_PARTY_NOTICES.md'){
 Copy-Item -LiteralPath "$Payload\$file" -Destination $Output
}
Copy-Item -LiteralPath "$PSScriptRoot\README.ar.txt" -Destination "$Output\README.ar.txt"
& $compiler /nologo /target:winexe /codepage:65001 /platform:x64 /define:PORTABLE /optimize+ "/win32icon:$windows\orax.ico" "/win32manifest:$PSScriptRoot\Portable.manifest" /r:System.Security.dll /r:Microsoft.CSharp.dll /r:System.Web.Extensions.dll /r:System.ServiceProcess.dll "/r:$Output\Microsoft.Web.WebView2.Core.dll" "/r:$Output\Microsoft.Web.WebView2.WinForms.dll" "/out:$Output\DumpCat.exe" "$windows\Desktop.cs" "$windows\DesktopTools.cs" "$windows\Service.cs" "$PSScriptRoot\Portable.cs"
if($LASTEXITCODE){throw 'Portable launcher compilation failed'}
if($Runtime){
 if(!(Test-Path -LiteralPath "$Runtime\msedgewebview2.exe")){throw 'Incomplete fixed version runtime'}
 Copy-Item -LiteralPath $Runtime -Destination "$Output\WebView2" -Recurse
}
if(Test-Path "$Output\Profile"){throw 'Never package a profile'}
Add-Type -AssemblyName System.IO.Compression.FileSystem
[IO.Compression.ZipFile]::CreateFromDirectory($Output,"$Output.zip",[IO.Compression.CompressionLevel]::Optimal,$true)
