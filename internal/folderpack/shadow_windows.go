package folderpack

import (
	"bufio"
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// The child owns exactly one snapshot. Closing stdin (including on parent
// exit) releases it in finally. Never enumerate or remove unrelated copies.
// Input is a validated drive letter only, never a shell-interpolated path.
const shadowScript = `
$ErrorActionPreference='Stop'
$volume=[Console]::ReadLine()
if($volume -notmatch '^[A-Za-z]:\\$'){exit 2}
$r=Invoke-CimMethod -ClassName Win32_ShadowCopy -MethodName Create -Arguments @{Volume=$volume;Context='ClientAccessible'}
if($r.ReturnValue -ne 0){exit 3}
$filter="ID='$($r.ShadowID)'"
try {
 $snap=Get-CimInstance -ClassName Win32_ShadowCopy -Filter $filter
 if(!$snap){throw 'Missing snapshot'}
 [Console]::WriteLine($snap.DeviceObject)
 [void][Console]::ReadLine()
} finally {
 Get-CimInstance -ClassName Win32_ShadowCopy -Filter $filter | Remove-CimInstance
}
`

var shadowPattern=regexp.MustCompile(`^\\\\\?\\GLOBALROOT\\Device\\HarddiskVolumeShadowCopy[0-9]+$`)

func openShadow(ctx context.Context, volume string) (string,func() error,error) {
	failure:=errors.New("تعذّر إنشاء لقطة VSS. تحقّق من صلاحيات المسؤول ودعم القرص وخدمة النسخ الاحتياطي")
	if !regexp.MustCompile(`^[A-Za-z]:$`).MatchString(volume) {return "",nil,failure}
	system,err:=windows.GetSystemDirectory()
	if err!=nil{return "",nil,err}
	cmd:=exec.Command(filepath.Join(system,"WindowsPowerShell","v1.0","powershell.exe"),"-NoLogo","-NoProfile","-NonInteractive","-Command",shadowScript)
	prepareCommand(cmd)
	in,err:=cmd.StdinPipe()
	if err!=nil{return "",nil,err}
	out,err:=cmd.StdoutPipe()
	if err!=nil{return "",nil,err}
	if err=cmd.Start();err!=nil{return "",nil,err}
	release:=func()error{
		in.Close()
		return cmd.Wait()
	}
	if _,err=in.Write([]byte(volume+"\\\n"));err!=nil{release();return "",nil,failure}
	ready:=make(chan string,1)
	go func(){
		line,_:=bufio.NewReader(out).ReadString('\n')
		ready<-strings.TrimSpace(line)
	}()
	select{
	case device:=<-ready:
		if shadowPattern.MatchString(device){return device,release,nil}
	case <-ctx.Done():
	case <-time.After(90*time.Second):
	}
	release()
	return "",nil,failure
}
