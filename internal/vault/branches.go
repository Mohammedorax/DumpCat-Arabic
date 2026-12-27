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
type RunSummary struct {
	At       int64  `json:"at"`
	Status   string `json:"status"`
	Verified bool   `json:"verified,omitempty"`
}

func (j *Job) record() {
	item := RunSummary{At: j.Last, Status: j.Status, Verified: j.Status == "success" && j.Trial}
	j.History = append([]RunSummary{item}, j.History[:min(4, len(j.History))]...)
}

type BranchJob struct {
	History  []RunSummary `json:"history,omitempty"`
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Status   string       `json:"status"`
	Last     int64        `json:"last"`
	Verified int64        `json:"verified"`
	CanRun   bool         `json:"can_run"`
}

type branchView struct {
	Grant string      `json:"grant"`
	Jobs  []BranchJob `json:"jobs"`
}

type branchRequest struct {
	Grant, Job, Nonce string
	Time              int64
}

func (m *Manager) branchView(d *Device) branchView {
	v := branchView{Grant: d.Grant}
	for _, k := range d.Shared {
		if j := m.job(k); j != nil {
			v.Jobs = append(v.Jobs, BranchJob{
				ID: j.ID, Name: j.Name, Status: j.Status, Last: j.Last,
				Verified: j.VerifiedAt, CanRun: d.AllowRun && j.Enabled,
				History: slices.Clone(j.History),
			})
		}
	}
	return v
}

func branchRead(dir, name string, out any) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 128<<10 {
		return errors.New("invalid branch metadata")
	}
	return json.NewDecoder(io.LimitReader(f, 128<<10)).Decode(out)
}

func (m *Manager) grant(d *Device, jobs []string, run bool) error {
	if d == nil || len(jobs) > 64 {
		return errors.New("راجع الجهاز والمهام المحددة")
	}
	for _, k := range jobs {
		if !safeID.MatchString(k) || m.job(k) == nil {
			return errors.New("المهمة غير متاحة")
		}
	}
	old := *d
	d.Shared = slices.Clone(jobs)
	d.AllowRun = run && len(jobs) > 0
	d.Grant = id()
	if len(jobs) == 0 {
		d.Grant = ""
	}
	if err := m.save(); err != nil {
		*d = old
		return err
	}
	if len(jobs) == 0 {
		os.Remove(filepath.Join(m.out(d.ID), "status.orax"))
	}
	return nil
}

func (m *Manager) accept(d *Device, q branchRequest, now int64) error {
	if d == nil || !m.Enabled || !d.AllowRun || !safeID.MatchString(q.Grant) || q.Grant != d.Grant ||
		!safeID.MatchString(q.Nonce) || !slices.Contains(d.Shared, q.Job) || q.Time < now-120 || q.Time > now+10 ||
		now-d.LastRun < 60 || q.Time <= d.LastRequest {
		return errors.New("طلب منتهي أو غير مصرح به")
	}
	j := m.job(q.Job)
	if j == nil || !j.Enabled || m.running[j.ID] != nil {
		return errors.New("المهمة غير متاحة")
	}
	// Persist consumption before starting, so a restart cannot replay the request.
	old := *d
	d.LastRequest, d.LastRun = q.Time, now
	d.Grant = id()
	if err := m.save(); err != nil {
		*d = old
		return err
	}
	err := m.start(j)
	if err == nil {
		m.st.Audit(nil, "peer:"+d.ID, "vault.remote_run", j.ID, q.Nonce, "")
	}
	return err
}

func (m *Manager) requestRun(d *Device, job string) error {
	if d == nil || !d.Online || !safeID.MatchString(job) || !safeID.MatchString(d.remoteGrant) {
		return errors.New("الجهاز غير متصل أو لا توجد صلاحية")
	}
	for _, j := range d.Remote {
		if j.ID == job && j.CanRun {
			return put(m.out(d.ID), "run.orax", branchRequest{d.remoteGrant, job, id(), time.Now().Unix()})
		}
	}
	return errors.New("لم يسمح الفرع بتشغيل المهمة")
}

func (v branchView) valid() bool {
	if len(v.Jobs) > 64 || !safeID.MatchString(v.Grant) {
		return false
	}
	for _, j := range v.Jobs {
		if !safeID.MatchString(j.ID) || len(j.Name) > 512 || len(j.History) > 5 || len(j.Status) > 24 {
			return false
		}
		for _, h := range j.History {
			switch h.Status {
			case "success", "failed", "canceled", "interrupted":
			default:
				return false
			}
		}
	}
	return true
}

// Called under the manager lock. Keep the last snapshot for offline display.
func (m *Manager) branches(d *Device) {
	if !d.Online {
		return
	}
	in, out := m.in(d.ID), m.out(d.ID)
	var v branchView
	if branchRead(in, "status.orax", &v) == nil && v.valid() {
		d.remoteGrant, d.Remote = v.Grant, v.Jobs
	} else {
		d.remoteGrant, d.Remote = "", nil
	}
	if len(d.Shared) == 0 {
		if d.published {
			os.Remove(filepath.Join(out, "status.orax"))
			d.published = false
		}
		return
	}
	var q branchRequest
	if d.AllowRun && branchRead(in, "run.orax", &q) == nil && q.Grant == d.Grant {
		_ = m.accept(d, q, time.Now().Unix())
	}
	if err := put(out, "status.orax", m.branchView(d)); err != nil {
		m.Error = err.Error()
		return
	}
	d.published = true
}
