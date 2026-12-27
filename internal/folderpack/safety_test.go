package folderpack

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestChangeGuardAndLockedRetention(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "source")
	must(t,os.Mkdir(src,0700))
	for i:=0;i<10;i++ {
		must(t,os.WriteFile(filepath.Join(src,fmt.Sprint(i)),[]byte("protected"),0600))
	}
	ctx:=context.Background()
	opt:=Options{Sources:[]string{src}, Dest:filepath.Join(root,"store"), Format:"zstd", Threads:1}
	first,err:=Backup(ctx,opt)
	must(t,err)
	opt.Baseline=first
	second,err:=Backup(ctx,opt)
	must(t,err)
	for i:=0;i<3;i++ {must(t,os.Remove(filepath.Join(src,fmt.Sprint(i))))}
	if _,err=Backup(ctx,opt);err==nil{t.Fatal("missed 30% deletion")}
	opt.Baseline=""
	third,err:=Backup(ctx,opt)
	must(t,err)
	must(t,PruneEligible(opt.Dest,1,map[string]bool{first:false,second:true,third:true}))
	if _,err=os.Stat(second);!os.IsNotExist(err){t.Fatal("expired archive retained")}
	must(t,TrialRestore(ctx,first,""))
	must(t,TrialRestore(ctx,third,""))
	files,err:=Files(third)
	must(t,err)
	must(t,os.WriteFile(files[0],[]byte("damage"),0600))
	if TrialRestore(ctx,third,"")==nil{t.Fatal("corruption not detected")}
	dirs,err:=filepath.Glob(filepath.Join(opt.Dest,".orax-check-*"))
	must(t,err)
	if len(dirs)>0{t.Fatal("left temporary trial data")}
}
