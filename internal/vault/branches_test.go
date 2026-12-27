package vault

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"dumpcat/internal/secret"
	"dumpcat/internal/store"
)

func TestBranchPermissions(t *testing.T) {
	root:=t.TempDir()
	box,err:=secret.Load(filepath.Join(root,"master.key"),"")
	if err!=nil{t.Fatal(err)}
	db,err:=store.Open(filepath.Join(root,"db"),box)
	if err!=nil{t.Fatal(err)}
	defer db.Close()
	src:=filepath.Join(root,"files")
	if err=os.Mkdir(src,0700);err!=nil{t.Fatal(err)}
	if err=os.WriteFile(filepath.Join(src,"sample"),[]byte("file"),0600);err!=nil{t.Fatal(err)}
	m:=&Manager{st:db,root:root,ctx:context.Background(),running:map[string]context.CancelFunc{}}
	m.Enabled=true
	j:=&Job{ID:id(),Enabled:true,Sources:[]string{src},Name:"test",Dest:filepath.Join(root,"output"),Format:"zip",Trial:true}
	m.Jobs=[]*Job{j}
	d:=&Device{ID:"sample"}
	m.Devices=[]*Device{d}
	now:=time.Now().Unix()
	if err=m.grant(d,[]string{j.ID},false);err!=nil{t.Fatal(err)}
	req:=branchRequest{d.Grant,j.ID,id(),now}
	if m.accept(d,req,now)==nil{t.Fatal("read-only peer could start a job")}
	if err=m.grant(d,[]string{j.ID},true);err!=nil{t.Fatal(err)}
	if m.accept(d,req,now)==nil{t.Fatal("stale grant")}
	req.Grant=d.Grant
	if m.accept(d,req,now+121)==nil{t.Fatal("expired request")}
	bad:=req
	bad.Job=id()
	if m.accept(d,bad,now)==nil{t.Fatal("unlisted job")}
	m.mu.Lock()
	err=m.accept(d,req,now)
	m.mu.Unlock()
	if err!=nil{t.Fatal(err)}
	m.Wait()
	if j.Status!="success"||j.VerifiedAt==0{t.Fatal(j.Status,j.Error)}
	view := m.branchView(d)
	if !view.valid() || len(view.Jobs)!=1 || len(view.Jobs[0].History)!=1 || !view.Jobs[0].History[0].Verified {
		t.Fatal("expected verified remote job history",view)
	}
	for range 7 { j.record() }
	if len(j.History)!=5 || len(view.Jobs[0].History)!=1 {t.Fatal("history bound or snapshot")}
	view.Jobs[0].History[0].Status="untrusted"
	if view.valid() {t.Fatal("invalid remote status")}
	if m.accept(d,req,now+65)==nil{t.Fatal("duplicate run")}
	if err=m.grant(d,nil,false);err!=nil||d.AllowRun||len(m.branchView(d).Jobs)!=0{t.Fatal("revoke")}
}

func TestWorkerHost(t *testing.T){
	for _,bad:=range []string{"127.0.0.1","https://x.account.workers.dev","worker.account.workers.dev/path","user@worker.account.workers.dev","a.account.workers.dev.invalid"}{
		if ValidWorker(bad){t.Fatal(bad)}
	}
	if !ValidWorker("oraxbak-pair-dev.example.workers.dev")||!ValidWorker(""){t.Fatal("worker host or disabled")}
}
