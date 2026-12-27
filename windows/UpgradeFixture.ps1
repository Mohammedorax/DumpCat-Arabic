# Isolated migration fixtures, never a source of user updates.
[CmdletBinding()]
param(
    [Parameter(Mandatory)][ValidateSet('v2.4.0','v2.5.0','v2.6.0')][string]$Version,
    [Parameter(Mandatory)][ValidateSet('portable','installers')][string]$Kind,
    [Parameter(Mandatory)][string]$Destination,
    [ValidateSet('auto','artifact','source')][string]$Mode='auto'
)
$ErrorActionPreference='Stop'
$PSNativeCommandUseErrorActionPreference=$true
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or !$IsWindows) {throw 'Use a disposable Windows runner'}
if ($env:WINDOWS_SIGN_PFX -or $env:WINDOWS_SIGN_PASSWORD) {throw 'Historical builds must not use signing credentials'}
$repo='Mohammedorax/OraxBAK'
$spec=@{
    'v2.4.0'=@{ commit='097f95d02d405122ae9bbcd45023454e350c6a97'; run='51950594861'; portable='eae8a50713f3d0f0d706f529063f4c1b0266534c4576d1aafa47d3c1a39d6c27' }
    'v2.5.0'=@{ commit='aee5a0434e6d239c4fcf80f47536aa2cabbd8b9a'; run='51963176034'; portable='6b965fa05ca48c8469e4917cab1fd402cddf2d82405d929140d7c678b1055e87' }
    'v2.6.0'=@{ commit='ab233d6fd11342624dfb9ab1c5cdac2e97bef584'; run='52072349903'; portable='604cc73ba2a5b10fc89be924a7117e1394260015da906b3645c6cc4de126fbfc'; installers='f568961213ceb64325fce160248729396d9fd81f462e8c4a58cbd1cbecd0b6ac' }
}[$Version]
if (!$spec[$Kind]) {throw "Unsupported fixture $Version $Kind"}
$file=if($Kind -eq 'portable'){'DumpCat-Portable-Lite.zip'}else{'Setup-Lite.exe'}
$dest=$ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($Destination)
if (Test-Path -LiteralPath $dest) {throw 'Fixture destination already exists'}
$stage=(New-Item -ItemType Directory -Path (Join-Path $env:RUNNER_TEMP ('fixture-'+[guid]::NewGuid()))).FullName
$original=$false
if ($Mode -ne 'source' -and $env:GH_TOKEN) {
    # Listing by name also handles deletion of the historical workflow run.
    # Anything older than this window can be reconstructed from its pinned source.
    $items=(gh api "repos/$repo/actions/artifacts?name=$Kind&per_page=100" | ConvertFrom-Json).artifacts
    $item=@($items | Where-Object {
        $_.workflow_run.id -eq $spec.run -and $_.name -eq $Kind -and !$_.expired
    })
    if ($item.Count -gt 1) {throw 'Ambiguous fixture artifact'}
    if ($item.Count -eq 1) {
        if ($item[0].workflow_run.head_sha -cne $spec.commit) {throw "Unexpected build for $Version"}
        gh run download $spec.run --repo $repo --name $Kind --dir $stage
        $path=Join-Path $stage $file
        if ((Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash -ne $spec[$Kind]) {throw "Invalid original $Version $Kind"}
        $original=$true
    }
}
if (!$original -and $Mode -eq 'artifact') {throw "Original artifact unavailable for $Version $Kind"}
if (!$original) {
    # Pin the entire source tree, not a mutable branch or tag. Never trust a
    # downloaded binary with a different hash as a replacement for a rebuild.
    Push-Location $stage
    $token=$env:GH_TOKEN
    $env:GH_TOKEN=$null
    try {
        git init -q
        git fetch --quiet --no-tags --depth=1 "https://github.com/$repo.git" $spec.commit
        git checkout --quiet --detach FETCH_HEAD
        if ((git rev-parse HEAD) -cne $spec.commit -or (Get-Content VERSION -Raw).Trim() -cne $Version.Substring(1)) {throw 'Historical source mismatch'}
        go mod vendor
        go mod verify
        New-Item -ItemType Directory windows/dist -Force | Out-Null
        go build -mod=vendor -trimpath -ldflags "-s -w" -o windows/dist/DumpCat-Arabic.exe ./cmd/dumpcat
        if ((& .\windows\dist\DumpCat-Arabic.exe version) -cne "DumpCat $($Version.Substring(1))") {throw 'Historical engine mismatch'}
        nuget install Microsoft.Web.WebView2 -Version 1.0.2903.40 -OutputDirectory packages -ExcludeVersion -NonInteractive -Source https://api.nuget.org/v3/index.json
        Copy-Item packages/Microsoft.Web.WebView2/lib/net462/Microsoft.Web.WebView2.Core.dll,packages/Microsoft.Web.WebView2/lib/net462/Microsoft.Web.WebView2.WinForms.dll,packages/Microsoft.Web.WebView2/runtimes/win-x64/native/WebView2Loader.dll,NOTICE,LICENSE,THIRD_PARTY_NOTICES.md windows/dist
        if ($Kind -eq 'installers') {
            & .\windows\Build.cmd --lite-prepared
            if ($LASTEXITCODE) {throw 'Historical installer build failed'}
            $path=Join-Path $stage "windows/dist/$file"
        } else {
            if ($Version -ne 'v2.4.0') { & .\windows\Transport.ps1 windows/dist }
            & .\windows\portable\Build.ps1 -Payload windows/dist -Output "$stage\DumpCat-Portable-Lite"
            $path=Join-Path $stage $file
        }
    } finally {
        $env:GH_TOKEN=$token
        Pop-Location
    }
}
$hash=(Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash
[IO.File]::Copy($path,$dest,$false)
if ((Get-FileHash -LiteralPath $dest).Hash -ne $hash) {throw 'Fixture copy mismatch'}
$origin=if($original){'original'}else{'rebuilt'}
Write-Host "PASS $origin $Version $Kind commit=$($spec.commit) SHA256=$hash"
