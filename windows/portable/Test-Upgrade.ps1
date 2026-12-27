param([Parameter(Mandatory=$true)][string]$Zip)
$ErrorActionPreference='Stop'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted') { throw 'Requires disposable hosted VM' }
$PSNativeCommandUseErrorActionPreference=$true
# Test only packaged builds. Run no installer or background service.
$versions = [ordered]@{
    'v2.4.0' = 'eae8a50713f3d0f0d706f529063f4c1b0266534c4576d1aafa47d3c1a39d6c27'
    'v2.5.0' = '6b965fa05ca48c8469e4917cab1fd402cddf2d82405d929140d7c678b1055e87'
    'v2.6.0' = '604cc73ba2a5b10fc89be924a7117e1394260015da906b3645c6cc4de126fbfc'
}
$lab=New-Item -ItemType Directory -Path (Join-Path $env:RUNNER_TEMP ('orax-upgrade-'+[guid]::NewGuid()))
$built=Join-Path $lab 'built'
[IO.Compression.ZipFile]::ExtractToDirectory($Zip,$built)
$app=(Get-ChildItem -LiteralPath $built -Directory | Select-Object -First 1).FullName
$flags=[Reflection.BindingFlags]'Static,NonPublic'
$stage=[Reflection.Assembly]::LoadFile("$app\DumpCat.exe").GetType('Desktop').GetMethod('StageZip',$flags)
$swap=[Reflection.Assembly]::LoadFile("$app\PortableUpdate.exe").GetType('Desktop').GetMethod('Swap',$flags)
$digest='sha256:'+(Get-FileHash -LiteralPath $Zip).Hash.ToLowerInvariant()
foreach($version in $versions.Keys) {
    $archive=Join-Path $lab "$version.zip"
    $url="https://github.com/Mohammedorax/DumpCat-Arabic/releases/download/$version/DumpCat-Portable-Lite.zip"
    Invoke-WebRequest $url -OutFile $archive -MaximumRetryCount 3
    if((Get-FileHash -LiteralPath $archive).Hash -ne $versions[$version]){throw "Unexpected archive for $version"}
    $dir=Join-Path $lab $version
    [IO.Compression.ZipFile]::ExtractToDirectory($archive,$dir)
    $root=(Get-ChildItem -LiteralPath $dir -Directory | Select-Object -First 1).FullName
    $engine=Join-Path $root 'Engine\DumpCat-Arabic.exe'
    $old=(Get-FileHash -LiteralPath $engine).Hash
    $profile=Join-Path $root 'Profile'
    $data=Join-Path $profile 'data'
    $work=Join-Path $profile 'swap-test'
    $previous=Join-Path $profile 'Previous'
    $null=New-Item -ItemType Directory -Path $work,$data
    & $engine user add -data-dir $data -u upgrade_qa -r viewer -p ([guid]::NewGuid().ToString('N'))
    $db=Join-Path $data 'dumpcat.db'
    $key=Join-Path $data 'master.key'
    $keyHash=(Get-FileHash -LiteralPath $key).Hash
    $before=(Get-FileHash -LiteralPath $db).Hash
    # Reflection requires raw strings. Join-Path can return a wrapped PSObject.
    $stage.Invoke($null,@("$Zip","$digest","$work",$false))
    $swap.Invoke($null,@("$root","$work\payload","$previous"))
    if ((Get-FileHash -LiteralPath $engine).Hash -ne (Get-FileHash "$app\Engine\DumpCat-Arabic.exe").Hash -or
        (Get-FileHash -LiteralPath $db).Hash -ne $before) {throw "Incomplete swap or modified profile $version"}
    $rows=& $engine user list -data-dir $data
    if (($rows -join ' ') -notmatch 'upgrade_qa\s+viewer') {throw "Profile migration failed $version"}
    @'
import sys, sqlite3
with sqlite3.connect(sys.argv[1]) as db:
    assert db.execute("pragma integrity_check").fetchall() == [('ok',)]
    assert db.execute("pragma user_version").fetchone()[0] >= 12
    assert {'verification', 'checked_at', 'check_error'} <= {x[1] for x in db.execute("pragma table_info(run_locations)")}
'@ | python - $db
    $migrated=(Get-FileHash -LiteralPath $db).Hash
    $swap.Invoke($null,@("$root","$previous","$previous"))
    if ((Get-FileHash -LiteralPath $engine).Hash -ne $old -or
        (Get-FileHash -LiteralPath $db).Hash -ne $migrated) {throw "Rollback modified profile $version"}
    $rows=& $engine user list -data-dir $data
    if (($rows -join ' ') -notmatch 'upgrade_qa\s+viewer' -or
        (Get-FileHash -LiteralPath $key).Hash -ne $keyHash) {throw "Profile unavailable after rollback $version"}
    Write-Output "PASS $version upgrade, catalog migration, rollback, key and viewer profile"
}
