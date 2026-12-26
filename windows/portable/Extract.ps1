$ErrorActionPreference="Stop"
$setup=[Reflection.Assembly]::LoadFile((Resolve-Path 'qa\Setup-Lite.exe').Path)
$folder=New-Item -ItemType Directory -Path 'qa\payload'
foreach($file in 'DumpCat-Arabic.exe','Microsoft.Web.WebView2.Core.dll','Microsoft.Web.WebView2.WinForms.dll','WebView2Loader.dll','LICENSE','NOTICE','THIRD_PARTY_NOTICES.md'){
 $inputFile=$setup.GetManifestResourceStream("$file.gz")
 $gz=[IO.Compression.GZipStream]::new($inputFile,[IO.Compression.CompressionMode]::Decompress)
 $outputFile=[IO.File]::Create((Join-Path $folder.FullName $file))
 try{$gz.CopyTo($outputFile)}finally{$outputFile.Dispose();$gz.Dispose();$inputFile.Dispose()}
}
