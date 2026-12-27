package folderpack

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestShadowLockedFile(t *testing.T) {
	if os.Getenv("ORAX_TEST_SHADOW")!="1"{t.Skip("requires an elevated disposable Windows machine")}
	root:=t.TempDir()
	src:=filepath.Join(root,"source")
	must(t,os.Mkdir(src,0700))
	file:=filepath.Join(src,"locked.txt")
	must(t,os.WriteFile(file,[]byte("OraxBAK"),0600))
	p,err:=windows.UTF16PtrFromString(file)
	must(t,err)
	h,err:=windows.CreateFile(p,windows.GENERIC_READ,0,nil,windows.OPEN_EXISTING,windows.FILE_ATTRIBUTE_NORMAL,0)
	must(t,err)
	defer windows.CloseHandle(h)
	ctx:=context.Background()
	o:=Options{Sources:[]string{src},Dest:filepath.Join(root,"backups"),Format:"zip"}
	if _,err=Backup(ctx,o);err==nil {t.Fatal("expected sharing violation")}
	o.Shadow=true
	archive,err:=Backup(ctx,o)
	must(t,err)
	out:=filepath.Join(root,"out")
	must(t,Restore(ctx,archive,out,"",nil))
	data,err:=os.ReadFile(filepath.Join(out,"source","locked.txt"))
	must(t,err)
	if string(data)!="OraxBAK"{t.Fatal("restored data mismatch")}
}
