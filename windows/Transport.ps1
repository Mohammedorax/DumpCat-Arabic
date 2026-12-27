param([Parameter(Mandatory=$true)][string]$Destination)
$ErrorActionPreference='Stop'
$version='v2.2.0'
$name="syncthing-windows-amd64-$version"
$target=New-Item -ItemType Directory -Path $Destination -Force
$stage=New-Item -ItemType Directory -Path (Join-Path $env:TEMP ("DumpCat-Transport-"+[guid]::NewGuid().ToString('N')))
# Digest independently checked against upstream v2.2.0 before pinning.
if ($version -ne 'v2.2.0') { throw 'Update the transport digest with its version' }
$digest='sha256:b1d231de3656f3f0160f0cac88c6652da8e568827971a7b418b2c07de3184315'
$zip=Join-Path $stage.FullName 'runtime.zip'
Invoke-WebRequest "https://github.com/syncthing/syncthing/releases/download/$version/$name.zip" -OutFile $zip -MaximumRetryCount 3
if(("sha256:"+(Get-FileHash $zip).Hash) -ne $digest){throw 'Syncthing hash mismatch'}
Expand-Archive -LiteralPath $zip -DestinationPath $stage.FullName
$dir=Join-Path $stage.FullName $name
Copy-Item "$dir\syncthing.exe" $target.FullName
$notes=Join-Path $target.FullName 'syncthing-notices.txt'
"Syncthing $version / MPL-2.0 / source https://github.com/syncthing/syncthing/tree/$version" | Set-Content $notes -Encoding utf8
if(!(Test-Path "$dir\LICENSE.txt")){throw 'Missing Syncthing license'}
Get-ChildItem "$dir\*.txt" | ForEach-Object {Get-Content $_.FullName -Raw | Add-Content $notes -Encoding utf8}
& "$PSScriptRoot\Seven.ps1" -Destination $target.FullName
Write-Output "Verified transport $version $($digest)"
