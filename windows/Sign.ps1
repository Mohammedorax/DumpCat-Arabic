$ErrorActionPreference='Stop'
if(!$env:WINDOWS_SIGN_PFX){
 Write-Output 'No Authenticode publisher configured for this build'
 return
}
if(!$env:WINDOWS_SIGN_PASSWORD){throw 'Missing code signing password'}
$bytes=[Convert]::FromBase64String($env:WINDOWS_SIGN_PFX)
$cert=[Security.Cryptography.X509Certificates.X509Certificate2]::new($bytes,$env:WINDOWS_SIGN_PASSWORD,[Security.Cryptography.X509Certificates.X509KeyStorageFlags]::UserKeySet)
try{
 if(!$cert.HasPrivateKey -or !$cert.Verify()){throw 'Untrusted or invalid signing certificate'}
 foreach($path in $args){
  $result=Set-AuthenticodeSignature -FilePath $path -Certificate $cert -HashAlgorithm SHA256 -TimestampServer 'http://timestamp.digicert.com'
  if($result.Status -ne 'Valid' -or !$result.TimeStamperCertificate -or (Get-AuthenticodeSignature $path).Status -ne 'Valid'){throw "Signature verification failed for $path"}
 }
}finally{$cert.Dispose();[Array]::Clear($bytes,0,$bytes.Length)}
