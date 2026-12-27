param([Parameter(Mandatory=$true)][string]$Destination)
$ErrorActionPreference='Stop'
$tag='26.06'
$file="7z$($tag.Replace('.',''))-extra.7z"
$source="https://github.com/ip7z/7zip/releases/download/$tag/$file"
$headers=@{}
if ($env:GH_TOKEN) { $headers.Authorization="Bearer $env:GH_TOKEN" }
$release=Invoke-RestMethod -Headers $headers "https://api.github.com/repos/ip7z/7zip/releases/tags/$tag" -MaximumRetryCount 2
$asset=$release.assets | Where-Object name -eq $file
if ($asset.digest -notmatch '^sha256:[0-9a-f]{64}$'){throw 'Missing 7-Zip release digest'}
$stage=New-Item -ItemType Directory -Path (Join-Path $env:TEMP ("OraxBAK-7z-"+[guid]::NewGuid().ToString('N')))
$archive=Join-Path $stage.FullName $file
Invoke-WebRequest $source -OutFile $archive -MaximumRetryCount 3
if ("sha256:$((Get-FileHash $archive).Hash)" -ne $asset.digest){throw 'Unexpected 7-Zip digest'}
& "$env:ProgramFiles\7-Zip\7z.exe" x $archive "-o$($stage.FullName)" 'x64\7za.exe' 'License.txt' -y
if ($LASTEXITCODE -ne 0){throw 'Failed to unpack 7-Zip'}
Copy-Item -LiteralPath "$stage\x64\7za.exe" -Destination "$Destination\7za.exe"
$license=Get-Content -LiteralPath "$stage\License.txt" -Raw
if($license -notmatch 'LGPL'){throw 'Missing 7-Zip license'}
"7-Zip $tag by Igor Pavlov. Source and downloads https://github.com/ip7z/7zip/releases/tag/$tag", $license | Set-Content -Encoding utf8 "$Destination\7zip-license.txt"
Write-Output "Verified 7-Zip $tag $($asset.digest)"
