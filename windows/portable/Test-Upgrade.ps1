param([Parameter(Mandatory=$true)][string]$Zip,
      [ValidateSet('auto','artifact','source')][string]$Mode='auto')
$ErrorActionPreference='Stop'
if ($env:RUNNER_ENVIRONMENT -ne 'github-hosted') { throw 'Requires disposable hosted VM' }
$PSNativeCommandUseErrorActionPreference=$true
function Test-WindowsReleasePolicy([string]$Package,[string]$Expected) {
    foreach($exe in 'DumpCat.exe','PortableUpdate.exe') {
        $version=[Diagnostics.FileVersionInfo]::GetVersionInfo("$Package\$exe")
        if ($version.ProductVersion -cne $Expected -or $version.FileVersion -ne (($Expected -split '-')[0]+'.0')) {
            throw "Version mismatch in $exe (expected $Expected, got $($version.ProductVersion))"
        }
    }
    $policy=[Reflection.Assembly]::LoadFile("$Package\DumpCat.exe").GetType('ReleasePolicy',$true)
    $api=$policy.GetMethod('Endpoint')
    $allow=$policy.GetMethod('Allows')
    foreach ($local in '2.6.1-dev','2.6.1-beta.2','2.6','2.06.1','2.6.1.0') {
        foreach ($repair in $false,$true) {
            if ($null -ne $api.Invoke($null,@($local,$repair)) -or
                $allow.Invoke($null,@($local,'v2.6.0',$repair)) -or
                $allow.Invoke($null,@($local,'v3.0.0',$repair))) {
                throw "Non-release build allowed a network update or repair ($local)"
            }
        }
    }
    $base='https://api.github.com/repos/Mohammedorax/OraxBAK/releases'
    if ($api.Invoke($null,@('2.6.0',$false)) -cne "$base/latest" -or
        $api.Invoke($null,@('2.6.0',$true)) -cne "$base/tags/v2.6.0") {throw 'Unexpected Windows release URL'}
    if (!$allow.Invoke($null,@('2.6.0','v2.10.0',$false)) -or
        !$allow.Invoke($null,@('2.6.0','v2.6.0',$true)) -or
        $allow.Invoke($null,@('2.6.0','v2.6.0',$false)) -or
        $allow.Invoke($null,@('2.6.0','v2.5.0',$false))) {throw 'Incorrect stable update ordering'}
    if (!$allow.Invoke($null,@('2.8.0','v2.8.1',$false)) -or
        !$allow.Invoke($null,@('2.8.1','v2.8.1',$true)) -or
        $allow.Invoke($null,@('2.8.1','v2.6.0',$false)) -or
        $api.Invoke($null,@('2.8.1',$true)) -cne "$base/tags/v2.8.1") {throw 'Unexpected 2.8 release policy'}
    foreach($tag in '2.8.1','vv2.8.1','V2.8.1','v2.8','v2.8.1.0','v2.08.1','v2.8.1-rc','v2.8.1 ','v2.8.1/other','v2.8.1') {
        try {
            $repair=$tag -ceq 'v2.8.1'
            $null=$allow.Invoke($null,@('2.6.0',$tag,$repair))
            throw "Unexpectedly accepted invalid release or mismatched repair tag $tag"
        } catch {
            if ($_.Exception.GetBaseException() -isnot [IO.InvalidDataException]) {throw}
        }
    }
    Write-Output 'PASS Windows package versions, dev update isolation, stable update and exact repair'
}
function Test-PortableRecovery([string]$LabPath, [type]$Helper) {
    $private=[Reflection.BindingFlags]'Static,NonPublic'
    $check=$Helper.GetMethod('CheckPackage',$private)
    $exchange=$Helper.GetMethod('Swap',$private)
    $files=$Helper.GetField('Files',$private).GetValue($null)
    $parts=@($files | Where-Object {$_ -ne 'Engine'}) + @(
        'Engine\DumpCat-Arabic.exe','Engine\syncthing.exe','Engine\7za.exe','WebView2\msedgewebview2.exe'
    )
    $current="$LabPath\current"
    $candidate="$LabPath\candidate"
    $backup="$current\Profile\Previous"
    foreach($folder in $current,$candidate) {
        $null=New-Item -ItemType Directory -Path "$folder\Engine","$folder\WebView2"
        foreach($part in $parts){[IO.File]::WriteAllText("$folder\$part",$folder)}
    }
    $null=New-Item -ItemType Directory -Path $backup
    [IO.File]::WriteAllText("$backup\sentinel",'previous')
    [IO.File]::WriteAllText("$current\Profile\sentinel",'profile')
    $runtime="$candidate\WebView2\msedgewebview2.exe"
    [IO.File]::WriteAllText($runtime,'')
    try {
        $check.Invoke($null,@("$candidate",$true,$false))
        throw 'Empty runtime passed validation'
    } catch {
        if ($_.Exception.GetBaseException() -isnot [IO.InvalidDataException]) {throw}
    }
    [IO.File]::WriteAllText($runtime,$candidate)
    $check.Invoke($null,@("$candidate",$true,$false))
    # The final documentation file is locked after earlier components are eligible to move.
    $lock=[IO.File]::Open("$current\README.ar.txt",'Open','Read','Read')
    try {
        $exchange.Invoke($null,@("$current","$candidate","$backup"))
        throw 'Swap succeeded despite a locked component'
    } catch {
        $failure=$_.Exception.GetBaseException()
        if ($failure -isnot [IO.IOException] -and $failure -isnot [UnauthorizedAccessException]) {throw}
    } finally {$lock.Dispose()}
    foreach($folder in $current,$candidate) {
        foreach($part in $parts) {
            if([IO.File]::ReadAllText("$folder\$part") -ne $folder){throw "Rollback mixed $part"}
        }
    }
    if ([IO.File]::ReadAllText("$backup\sentinel") -ne 'previous' -or
        [IO.File]::ReadAllText("$current\Profile\sentinel") -ne 'profile') {throw 'Profile or previous version changed'}
    Write-Output 'PASS empty runtime rejected and interrupted swap reverted'
    Add-Type -TypeDefinition @'
public static class TemporaryLock {
    public static System.Threading.Tasks.Task ReleaseAfterDelay(System.IDisposable handle) {
        return System.Threading.Tasks.Task.Delay(600).ContinueWith(_ => handle.Dispose());
    }
}
'@
    $lock=[IO.File]::Open("$current\README.ar.txt",'Open','Read','Read')
    try {
        $release=[TemporaryLock]::ReleaseAfterDelay($lock)
        $exchange.Invoke($null,@("$current","$candidate","$backup"))
        $release.GetAwaiter().GetResult() | Out-Null
    } finally {$lock.Dispose()}
    foreach($part in $parts) {
        if([IO.File]::ReadAllText("$current\$part") -ne $candidate -or
           [IO.File]::ReadAllText("$backup\$part") -ne $current){throw "Incomplete retry for $part"}
    }
    if([IO.File]::ReadAllText("$current\Profile\sentinel") -ne 'profile'){throw 'Profile changed during retry'}
    Write-Output 'PASS transient file lock released and swap completed'
    foreach($tool in 'syncthing.exe','7za.exe'){
        $file="$backup\Engine\$tool"
        [IO.File]::Move($file,"$file.held")
        try {
            $exchange.Invoke($null,@("$current","$backup","$backup"))
            throw "Rollback accepted missing $tool"
        } catch {
            if ($_.Exception.GetBaseException() -isnot [IO.InvalidDataException]) {throw}
        } finally {
            if ([IO.File]::Exists("$file.held")) {[IO.File]::Move("$file.held",$file)}
        }
        foreach($part in $parts){
            if([IO.File]::ReadAllText("$current\$part") -ne $candidate -or
               [IO.File]::ReadAllText("$backup\$part") -ne $current){throw "Rollback moved $part before validation"}
        }
    }
    if([IO.File]::ReadAllText("$current\Profile\sentinel") -ne 'profile'){throw 'Rejected rollback changed profile'}
    # An older portable snapshot can genuinely predate both helpers.
    $legacy="$LabPath\legacy"
    $null=New-Item -ItemType Directory -Path "$legacy\Engine","$legacy\WebView2"
    foreach($part in $parts | Where-Object {$_ -notin 'Engine\syncthing.exe','Engine\7za.exe','WebView2\msedgewebview2.exe'}){
        [IO.File]::WriteAllText("$legacy\$part",$legacy)
    }
    try {
        $check.Invoke($null,@("$legacy",$false,$true))
        throw 'Lite accepted an unexpected WebView2 directory'
    } catch {
        if ($_.Exception.GetBaseException() -isnot [IO.InvalidDataException]) {throw}
    }
    [IO.Directory]::Delete("$legacy\WebView2")
    $check.Invoke($null,@("$legacy",$false,$true))
    Write-Output 'PASS missing rollback helpers and unexpected Lite runtime rejected, legacy snapshot accepted'
}
# Test only packaged builds. Run no installer or background service.
$versions = 'v2.4.0','v2.5.0','v2.6.0'
$lab=New-Item -ItemType Directory -Path (Join-Path $env:RUNNER_TEMP ('orax-upgrade-'+[guid]::NewGuid()))
$built=Join-Path $lab 'built'
[IO.Compression.ZipFile]::ExtractToDirectory($Zip,$built)
$app=(Get-ChildItem -LiteralPath $built -Directory | Select-Object -First 1).FullName
$flags=[Reflection.BindingFlags]'Static,NonPublic'
$stage=[Reflection.Assembly]::LoadFile("$app\DumpCat.exe").GetType('Desktop').GetMethod('StageZip',$flags)
$swap=[Reflection.Assembly]::LoadFile("$app\PortableUpdate.exe").GetType('Desktop').GetMethod('Swap',$flags)
Test-WindowsReleasePolicy $app ((Get-Content -LiteralPath "$PSScriptRoot\..\..\VERSION" -Raw).Trim())
Test-PortableRecovery $lab.FullName $swap.DeclaringType
$digest='sha256:'+(Get-FileHash -LiteralPath $Zip).Hash.ToLowerInvariant()
foreach($version in $versions) {
    $archive=Join-Path $lab "$version.zip"
    & "$PSScriptRoot\..\UpgradeFixture.ps1" -Version $version -Kind portable -Destination $archive -Mode $Mode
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
    assert db.execute("pragma user_version").fetchone()[0] >= 14
    assert {'verification', 'checked_at', 'check_error'} <= {x[1] for x in db.execute("pragma table_info(run_locations)")}
'@ | python - $db
    $migrated=(Get-FileHash -LiteralPath $db).Hash
    $swap.Invoke($null,@("$root","$previous","$previous"))
    if ((Get-FileHash -LiteralPath $engine).Hash -ne $old -or
        (Get-FileHash -LiteralPath $db).Hash -ne $migrated) {throw "Rollback modified profile $version"}
    $rows=& $engine user list -data-dir $data
    if (($rows -join ' ') -notmatch 'upgrade_qa\s+viewer' -or
        (Get-FileHash -LiteralPath $key).Hash -ne $keyHash) {throw "Profile unavailable after rollback $version"}
    # Repeat the upgrade after rollback to catch stale Previous/transaction state.
    $again=Join-Path $profile 'retry-test'
    $null=New-Item -ItemType Directory -Path $again
    $stage.Invoke($null,@("$Zip","$digest","$again",$false))
    $swap.Invoke($null,@("$root","$again\payload","$previous"))
    $rows=& $engine user list -data-dir $data
    if (($rows -join ' ') -notmatch 'upgrade_qa\s+viewer' -or
        (Get-FileHash -LiteralPath $engine).Hash -ne (Get-FileHash "$app\Engine\DumpCat-Arabic.exe").Hash -or
        (Get-FileHash -LiteralPath $key).Hash -ne $keyHash) {throw "Repeat upgrade failed $version"}
    Write-Output "PASS $version upgrade, catalog migration, rollback, repeat upgrade, key and viewer profile"
}
