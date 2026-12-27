param([Parameter(Mandatory=$true)][string]$Destination)
$ErrorActionPreference='Stop'
$version='v2.2.0'
$name="syncthing-windows-amd64-$version"
$target=New-Item -ItemType Directory -Path $Destination -Force
$stage=New-Item -ItemType Directory -Path (Join-Path $env:TEMP ("DumpCat-Transport-"+[guid]::NewGuid().ToString('N')))
$meta=Invoke-RestMethod "https://api.github.com/repos/syncthing/syncthing/releases/tags/$version" -MaximumRetryCount 3
$asset=$meta.assets | Where-Object name -eq "$name.zip"
if($asset.digest -notmatch '^sha256:[0-9a-f]{64}$'){throw 'Missing Syncthing digest'}
$zip=Join-Path $stage.FullName 'runtime.zip'
Invoke-WebRequest "https://github.com/syncthing/syncthing/releases/download/$version/$name.zip" -OutFile $zip -MaximumRetryCount 3
if(("sha256:"+(Get-FileHash $zip).Hash) -ne $asset.digest){throw 'Syncthing hash mismatch'}
Expand-Archive -LiteralPath $zip -DestinationPath $stage.FullName
$dir=Join-Path $stage.FullName $name
Copy-Item "$dir\syncthing.exe" $target.FullName
$notes=Join-Path $target.FullName 'syncthing-notices.txt'
"Syncthing $version / MPL-2.0 / source https://github.com/syncthing/syncthing/tree/$version" | Set-Content $notes -Encoding utf8
if(!(Test-Path "$dir\LICENSE.txt")){throw 'Missing Syncthing license'}
Get-ChildItem "$dir\*.txt" | ForEach-Object {Get-Content $_.FullName -Raw | Add-Content $notes -Encoding utf8}
& "$PSScriptRoot\Seven.ps1" -Destination $target.FullName
Write-Output "Verified transport $version $($asset.digest)"
