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
Copy-Item -LiteralPath "$Payload\DumpCat-Arabic.exe","$Payload\syncthing.exe","$Payload\syncthing-notices.txt","$Payload\7za.exe","$Payload\7zip-license.txt" -Destination $engine.FullName
foreach($file in 'Microsoft.Web.WebView2.Core.dll','Microsoft.Web.WebView2.WinForms.dll','WebView2Loader.dll','NOTICE','LICENSE','THIRD_PARTY_NOTICES.md'){
 Copy-Item -LiteralPath "$Payload\$file" -Destination $Output
}
Copy-Item -LiteralPath "$PSScriptRoot\README.ar.txt" -Destination "$Output\README.ar.txt"
$identity=Join-Path $Output 'BuildVersion.cs'
& "$windows\Version.ps1" -Destination $identity
& $compiler /nologo /target:winexe /codepage:65001 /platform:x64 /define:PORTABLE /r:System.IO.Compression.dll /r:System.IO.Compression.FileSystem.dll /optimize+ "/win32icon:$windows\orax.ico" "/win32manifest:$PSScriptRoot\Portable.manifest" /r:System.Security.dll /r:Microsoft.CSharp.dll /r:System.Web.Extensions.dll /r:System.ServiceProcess.dll "/r:$Output\Microsoft.Web.WebView2.Core.dll" "/r:$Output\Microsoft.Web.WebView2.WinForms.dll" "/out:$Output\DumpCat.exe" $identity "$windows\Desktop.cs" "$windows\DesktopTools.cs" "$windows\Service.cs" "$PSScriptRoot\Portable.cs" "$PSScriptRoot\Update.cs"
if($LASTEXITCODE){throw 'Portable launcher compilation failed'}
& $compiler /nologo /target:winexe /codepage:65001 /platform:x64 /define:UPDATER /optimize+ "/win32icon:$windows\orax.ico" /r:System.IO.Compression.dll /r:System.Web.Extensions.dll "/out:$Output\PortableUpdate.exe" $identity "$PSScriptRoot\Update.cs"
if($LASTEXITCODE){throw 'Update helper compilation failed'}
Remove-Item -LiteralPath $identity
& "$windows\Sign.ps1" "$Output\DumpCat.exe" "$Output\PortableUpdate.exe"
if($Runtime){
 if(!(Test-Path -LiteralPath "$Runtime\msedgewebview2.exe")){throw 'Incomplete fixed version runtime'}
 Copy-Item -LiteralPath $Runtime -Destination "$Output\WebView2" -Recurse
}
if(Test-Path "$Output\Profile"){throw 'Never package a profile'}
Add-Type -AssemblyName System.IO.Compression.FileSystem
[IO.Compression.ZipFile]::CreateFromDirectory($Output,"$Output.zip",[IO.Compression.CompressionLevel]::Optimal,$true)
