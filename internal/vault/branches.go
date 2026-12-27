package vault

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// The authenticated sync folder determines the peer. A remote request can
// name only an existing, explicitly shared job, never a path, SQL or command.
type BranchJob struct {
	ID string `json:"id"`
	Name string `json:"name"`
	Status string `json:"status"`
	Last int64 `json:"last"`
	Verified int64 `json:"verified"`
	CanRun bool `json:"can_run"`
}

type branchView struct {
	Grant string `json:"grant"`
	Jobs []BranchJob `json:"jobs"`
}

type branchRequest struct {
	Grant, Job, Nonce string
	Time int64
}

func (m *Manager) branchView(d *Device) branchView {
	v:=branchView{Grant:d.Grant}
	for _,k:=range d.Shared {
		if j:=m.job(k); j!=nil {
			v.Jobs=append(v.Jobs,BranchJob{j.ID,j.Name,j.Status,j.Last,j.VerifiedAt,d.AllowRun && j.Enabled})
		}
	}
	return v
}

func branchRead(dir, name string, out any) error {
	root, err:=os.OpenRoot(dir)
	if err!=nil{return err}
	defer root.Close()
	f,err:=root.Open(name)
	if err!=nil{return err}
	defer f.Close()
	info,err:=f.Stat()
	if err!=nil || !info.Mode().IsRegular() || info.Size()>65536{return errors.New("invalid branch metadata")}
	return json.NewDecoder(io.LimitReader(f,65536)).Decode(out)
}

func (m *Manager) grant(d *Device, jobs []string, run bool) error {
	if d==nil || len(jobs)>64{return errors.New("راجع الجهاز والمهام المحددة")}
	for _,k:=range jobs {
		if !safeID.MatchString(k)||m.job(k)==nil{return errors.New("المهمة غير متاحة")}
	}
	d.Shared=slices.Clone(jobs)
	d.AllowRun=run && len(jobs)>0
	d.Grant=id()
	if len(jobs)==0{d.Grant=""}
	if err:=m.save();err!=nil{return err}
	if len(jobs)==0{os.Remove(filepath.Join(m.out(d.ID),"status.orax"))}
	return nil
}

func (m *Manager) accept(d *Device, q branchRequest, now int64) error {
	if d==nil || !m.Enabled || !d.AllowRun || !safeID.MatchString(q.Grant) || q.Grant!=d.Grant ||
		!safeID.MatchString(q.Nonce) || !slices.Contains(d.Shared,q.Job) || q.Time<now-120 || q.Time>now+10 ||
		now-d.LastRun<60 || q.Time<=d.LastRequest {
		return errors.New("طلب منتهي أو غير مصرح به")
	}
	j:=m.job(q.Job)
	if j==nil || !j.Enabled || m.running[j.ID]!=nil{return errors.New("المهمة غير متاحة")}
	// Persist consumption before starting, so a restart cannot replay the request.
	d.LastRequest,d.LastRun=q.Time,now
	d.Grant=id()
	if err:=m.save();err!=nil{return err}
	err:=m.start(j)
	if err==nil {
		m.st.Audit(nil,"peer:"+d.ID,"vault.remote_run",j.ID,q.Nonce,"")
	}
	return err
}

func (m *Manager) requestRun(d *Device, job string) error {
	if d==nil || !d.Online || !safeID.MatchString(job) || !safeID.MatchString(d.remoteGrant) {
		return errors.New("الجهاز غير متصل أو لا توجد صلاحية")
	}
	for _,j:=range d.Remote {
		if j.ID==job && j.CanRun {
			return put(m.out(d.ID),"run.orax",branchRequest{d.remoteGrant,job,id(),time.Now().Unix()})
		}
	}
	return errors.New("لم يسمح الفرع بتشغيل المهمة")
}

// Called under the manager lock. Keep the last snapshot for offline display.
func (m *Manager) branches(d *Device) {
	if !d.Online {return}
	in,out:=m.in(d.ID),m.out(d.ID)
	var v branchView
	if branchRead(in,"status.orax",&v)==nil && len(v.Jobs)<=64 && safeID.MatchString(v.Grant){
		d.remoteGrant,d.Remote=v.Grant,v.Jobs
	}else{
		d.remoteGrant,d.Remote="",nil
	}
	if len(d.Shared)==0 {
		if d.published {os.Remove(filepath.Join(out,"status.orax"));d.published=false}
		return
	}
	var q branchRequest
	if d.AllowRun && branchRead(in,"run.orax",&q)==nil && q.Grant==d.Grant {
		_ = m.accept(d,q,time.Now().Unix())
	}
	if err:=put(out,"status.orax",m.branchView(d));err!=nil{m.Error=err.Error();return}
	d.published=true
}
