param([Parameter(Mandatory=$true)][string]$Destination)
$ErrorActionPreference='Stop'
# Both installers, both launchers and the portable helper use the same identity.
$label=(Get-Content -Raw -LiteralPath "$PSScriptRoot\..\VERSION").Trim()
if ($label -cnotmatch '^(?<core>(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*)\.(?:0|[1-9][0-9]*))(?:-dev)?\z') {
    throw "Invalid Windows build version: $label"
}
$numeric=$Matches.core+'.0'
[xml]$manifest=Get-Content -Raw -LiteralPath "$PSScriptRoot\portable\Portable.manifest"
if ($manifest.assembly.assemblyIdentity.version -cne $numeric) {throw 'Portable application manifest must match VERSION'}
@"
[assembly:System.Reflection.AssemblyVersion("$numeric")]
[assembly:System.Reflection.AssemblyFileVersion("$numeric")]
[assembly:System.Reflection.AssemblyInformationalVersion("$label")]
static partial class Desktop {
 internal const string Version="$label";
}
"@ | Set-Content -Encoding ascii -LiteralPath $Destination
