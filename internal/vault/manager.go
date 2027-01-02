// Package vault manages user-selected folder jobs and durable device deliveries.
package vault

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"dumpcat/internal/folderpack"
	"dumpcat/internal/peer"
	"dumpcat/internal/store"
	"dumpcat/internal/sysinfo"
	"github.com/robfig/cron/v3"
)

type Job struct {
	History       []RunSummary `json:"history,omitempty"`
	Guard         bool         `json:"guard"`
	SplitMB       int          `json:"split_mb"`
	Shadow        bool         `json:"shadow"`
	Trial         bool         `json:"trial"`
	ProtectedDays int          `json:"protected_days"`
	VerifiedAt    int64        `json:"verified_at"`
	SourceSize    int64        `json:"source_size"`
	PackedSize    int64        `json:"packed_size"`
	ID            string       `json:"id"`
	Name          string       `json:"name"`
	Sources       []string     `json:"sources"`
	Exclude       []string     `json:"exclude"`
	Dest          string       `json:"dest"`
	Format        string       `json:"format"`
	Level         int          `json:"level"`
	Threads       int          `json:"threads"`
	Keep          int          `json:"keep"`
	Schedule      string       `json:"schedule"`
	Devices       []string     `json:"devices"`
	Encrypted     bool         `json:"encrypted"`
	Enabled       bool         `json:"enabled"`
	Status        string       `json:"status"`
	Error         string       `json:"error"`
	Done          int64        `json:"done"`
	Total         int64        `json:"total"`
	Last          int64        `json:"last"`
}
type Device struct {
	Shared      []string    `json:"shared"`
	AllowRun    bool        `json:"allow_run"`
	Grant       string      `json:"grant"`
	LastRequest int64       `json:"last_request"`
	LastRun     int64       `json:"last_run"`
	Remote      []BranchJob `json:"remote"`
	remoteGrant string
	published   bool
	ID          string `json:"id"`
	Name        string `json:"name"`
	Online      bool   `json:"online"`
	Connection  string `json:"connection"`
}
type Archive struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Job         string `json:"job"`
	File        string `json:"file"`
	From        string `json:"from"`
	Time        int64  `json:"time"`
	Size        int64  `json:"size"`
	Encrypted   bool   `json:"encrypted"`
	LockedUntil int64  `json:"locked_until"`
}
type Transfer struct {
	Attempts int    `json:"attempts,omitempty"`
	RetryAt  int64  `json:"retry_at,omitempty"`
	Priority bool   `json:"priority"`
	ID       string `json:"id"`
	Name     string `json:"name"`
	Archive  string `json:"archive"`
	Device   string `json:"device"`
	Status   string `json:"status"`
	Done     int64  `json:"done"`
	Total    int64  `json:"total"`
	Error    string `json:"error"`
	Time     int64  `json:"time"`
}
type Settings struct {
	Enabled   bool   `json:"enabled"`
	Mode      string `json:"mode"`
	Up        int    `json:"up"`
	Down      int    `json:"down"`
	Receive   string `json:"receive"`
	Retention int    `json:"retention"`
}
type State struct {
	Settings
	ID        string      `json:"device_id"`
	Error     string      `json:"error"`
	Restore   string      `json:"restore"`
	Jobs      []*Job      `json:"jobs"`
	Devices   []*Device   `json:"devices"`
	Archives  []*Archive  `json:"archives"`
	Transfers []*Transfer `json:"transfers"`
}
type Request struct {
	Code, Token string
	AllowRun    bool
	Settings
	Action, ID, Password, Name, Dest, Device string
	Selected                                 []string
	Job                                      Job
}
type persistent struct {
	State
	Secrets        map[string]string
	LastDB         int64
	LastDBFinished int64
	PendingDB      map[string]bool
}
type Manager struct {
	mu   sync.Mutex
	ctx  context.Context
	root string
	st   *store.Store
	persistent
	running   map[string]context.CancelFunc
	engine    *peer.Engine
	alert     func(kind, status string)
	restoring bool
	wg        sync.WaitGroup
}

func id() string { var b [16]byte; rand.Read(b[:]); return hex.EncodeToString(b[:]) }
func New(ctx context.Context, st *store.Store, root string) *Manager {
	return NewWithAlerts(ctx, st, root, nil)
}

func (m *Manager) report(kind, status string) {
	if m.alert != nil && m.ctx.Err() == nil {
		m.alert(kind, status)
	}
}

func NewWithAlerts(ctx context.Context, st *store.Store, root string, alert func(string, string)) *Manager {
	m := &Manager{ctx: ctx, root: root, st: st, alert: alert, running: map[string]context.CancelFunc{}}
	m.Secrets = map[string]string{}
	m.Settings = Settings{Mode: "both", Receive: filepath.Join(root, "Received")}
	m.Devices = []*Device{}
	m.Jobs = []*Job{}
	m.Transfers = []*Transfer{}
	m.Archives = []*Archive{}
	if raw, ok := st.GetKV("vault250"); ok {
		if err := json.Unmarshal([]byte(raw), &m.persistent); err != nil {
			m.Error = err.Error()
			return m
		}
		for _, j := range m.Jobs {
			if j.Status == "running" {
				j.Status = "interrupted"
				j.record()
				j.Error = "توقفت المهمة قبل اكتمالها"
			}
		}
		for _, d := range m.Devices {
			d.Online = false
			d.published = true
		}
		if m.Restore == "running" {
			m.Restore = "توقفت الاستعادة قبل اكتمالها"
		}
	}
	m.wg.Add(2)
	go m.scheduleLoop()
	go m.loop()
	return m
}
func (m *Manager) Wait() { m.wg.Wait() }
func (m *Manager) save() error {
	b, e := json.Marshal(m.persistent)
	if e == nil {
		e = m.st.SetKV("vault250", string(b))
	}
	if e != nil {
		m.Error = e.Error()
	}
	return e
}
func (m *Manager) Snapshot() json.RawMessage {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, _ := json.Marshal(m.State)
	return b
}

// Only aggregate counts are included in external reports.
func (m *Manager) BranchStatus() (total, online, waiting, failed int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	total = len(m.Devices)
	for _, d := range m.Devices {
		if m.Enabled && d.Online {
			online++
		}
	}
	for _, t := range m.Transfers {
		if t.Status == "failed" && t.RetryAt == 0 {
			failed++
		} else if pending(t) {
			waiting++
		}
	}
	return
}
func (m *Manager) DeviceID() string { m.mu.Lock(); defer m.mu.Unlock(); return m.ID }
func (m *Manager) Busy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.running) > 0 || m.restoring
}
func (m *Manager) job(k string) *Job {
	for _, j := range m.Jobs {
		if j.ID == k {
			return j
		}
	}
	return nil
}
func (m *Manager) archive(k string) *Archive {
	for _, a := range m.Archives {
		if a.ID == k {
			return a
		}
	}
	return nil
}
func (m *Manager) device(k string) *Device {
	for _, d := range m.Devices {
		if d.ID == k {
			return d
		}
	}
	return nil
}
func (m *Manager) queue(a *Archive, d string) error {
	if m.Mode == "receive" || m.device(d) == nil {
		return errors.New("جهاز الإرسال غير متاح")
	}
	for _, t := range m.Transfers {
		if t.Archive == a.ID && t.Device == d && pending(t) {
			return nil
		}
	}
	m.Transfers = append([]*Transfer{queuedTransfer(a, d)}, m.Transfers...)
	return nil
}

func queuedTransfer(a *Archive, d string) *Transfer {
	return &Transfer{ID: id(), Name: a.Name, Archive: a.ID, Device: d, Status: "queued", Time: time.Now().Unix(), Total: a.Size}
}

// queueAll runs under m.mu after backup. Keep valid destinations even
// if another device has been unpaired. Prepend once in the same order
// as successive calls to queue, so consumers still see the same FIFO.
func (m *Manager) queueAll(a *Archive, devices []string) error {
	if len(devices) == 0 {
		return nil
	}
	if len(devices) == 1 || m.Mode == "receive" {
		return m.queue(a, devices[0])
	}
	paired := make(map[string]bool, len(m.Devices))
	for _, d := range m.Devices {
		paired[d.ID] = true
	}
	queued := make(map[string]bool)
	for _, t := range m.Transfers {
		if t.Archive == a.ID && pending(t) {
			queued[t.Device] = true
		}
	}
	var err error
	var added []*Transfer
	for _, d := range devices {
		if !paired[d] {
			err = errors.New("جهاز الإرسال غير متاح")
			continue
		}
		if !queued[d] {
			queued[d] = true
			added = append(added, queuedTransfer(a, d))
		}
	}
	if len(added) > 0 {
		slices.Reverse(added)
		m.Transfers = append(added, m.Transfers...)
	}
	return err
}

func pending(t *Transfer) bool { return t.Status != "canceled" && t.Status != "received" }
func (m *Manager) pinned(job string) bool {
	// Keep short queues and early matches allocation-free. Bound the
	// number of individual scans, then resolve remaining IDs in one pass.
	const direct = 16
	n := 0
	ids := map[string]bool{}
	for _, t := range m.Transfers {
		if !pending(t) {
			continue
		}
		if n < direct {
			n++
			if a := m.archive(t.Archive); a != nil && a.Job == job {
				return true
			}
			continue
		}
		ids[t.Archive] = true
	}
	for _, a := range m.Archives {
		if len(ids) == 0 {
			break
		}
		if ids[a.ID] {
			if a.Job == job {
				return true
			}
			// Match archive's first occurrence even for duplicate IDs.
			delete(ids, a.ID)
		}
	}
	return false
}
func inside(parent, path string) bool {
	r, e := filepath.Rel(parent, path)
	return e == nil && filepath.IsLocal(r)
}
func local(p string) bool {
	return filepath.IsAbs(p) && !strings.HasPrefix(p, `\\`) && !strings.HasPrefix(p, "//")
}
func (m *Manager) setJob(j Job, password string) error {
	if strings.TrimSpace(j.Name) == "" || len(j.Name) > 512 || len(j.Sources) < 1 || !local(j.Dest) || j.Keep < 0 || j.ProtectedDays < 0 || j.ProtectedDays > 3650 || j.Threads < 0 || j.Threads > 64 {
		return errors.New("تأكد من اسم المهمة والمسارات المحلية وعدد النسخ")
	}
	if j.SplitMB != 0 && (j.Format == "zstd" || j.SplitMB < 1 || j.SplitMB > 4096) {
		return errors.New("التقسيم متاح لصيغتي ZIP و7z حتى 4096 ميجابايت للجزء")
	}
	if j.Format != "zstd" && j.Format != "zip" && j.Format != "7z" {
		return errors.New("صيغة غير مدعومة")
	}
	if j.Schedule != "" && j.Schedule != "@backup" {
		if _, e := cron.ParseStandard(j.Schedule); e != nil {
			return e
		}
	}
	for _, s := range j.Sources {
		if !local(s) || inside(s, m.root) || inside(m.root, s) || inside(s, j.Dest) {
			return fmt.Errorf("مسار غير صالح أو متداخل مع مجلد البيانات أو الوجهة: %s", s)
		}
	}
	for _, d := range j.Devices {
		if m.device(d) == nil {
			return errors.New("جهاز غير مقترن")
		}
	}
	prev := m.job(j.ID)
	if j.ID != "" && (prev == nil || m.running[j.ID] != nil) {
		return errors.New("المهمة غير متاحة")
	}
	if prev == nil {
		j.ID = id()
	}
	if j.Encrypted {
		if j.Format != "zstd" {
			return errors.New("التشفير متاح مع Zstandard")
		}
		if password != "" {
			if len(password) < 10 {
				return errors.New("أدخل كلمة مرور طويلة من عشرة أحرف على الأقل")
			}
			cipher, e := m.st.Box().Encrypt(password)
			if e != nil {
				return e
			}
			m.Secrets[j.ID] = cipher
		}
		if m.Secrets[j.ID] == "" {
			return errors.New("كلمة المرور مطلوبة")
		}
	} else {
		delete(m.Secrets, j.ID)
	}
	j.Status = "idle"
	j.Error = ""
	j.Done = 0
	j.Total = 0
	j.Last = 0
	j.VerifiedAt, j.SourceSize, j.PackedSize = 0, 0, 0
	j.History = nil
	if prev != nil {
		j.History = prev.History
		j.Last = prev.Last
		j.VerifiedAt, j.SourceSize, j.PackedSize = prev.VerifiedAt, prev.SourceSize, prev.PackedSize
		*prev = j
	} else {
		m.Jobs = append(m.Jobs, &j)
	}
	if !j.Enabled || j.Schedule != "@backup" {
		delete(m.PendingDB, j.ID)
	}
	return nil
}
func (m *Manager) start(j *Job) error {
	if m.running[j.ID] != nil {
		return errors.New("المهمة تعمل بالفعل")
	}
	var pass string
	if j.Encrypted {
		p, e := m.st.Box().Decrypt(m.Secrets[j.ID])
		if e != nil || p == "" {
			return errors.New("تعذر فتح مفتاح المهمة")
		}
		pass = p
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.running[j.ID] = cancel
	j.Status = "running"
	j.Last = time.Now().Unix()
	j.Error = ""
	j.Done = 0
	j.Total = 0
	dir := filepath.Join(j.Dest, "DumpCat-"+j.ID)
	workers := j.Threads
	if workers == 0 {
		workers = min(4, max(1, runtime.NumCPU()/2))
	}
	opt := folderpack.Options{SplitMB: j.SplitMB, Shadow: j.Shadow, Sources: j.Sources, Exclude: j.Exclude, Dest: dir, Format: j.Format, Level: j.Level, Threads: sysinfo.Workers(workers), Password: pass, Progress: func(d, t int64) { m.mu.Lock(); j.Done = d; j.Total = t; m.mu.Unlock() }}
	if j.Guard {
		for _, a := range m.Archives {
			if a.Job == j.ID && a.From == "" && filepath.Dir(a.File) == dir {
				opt.Baseline = a.File
				break
			}
		}
	}
	trial := j.Trial
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
		path, err := folderpack.Backup(ctx, opt)
		if err == nil && trial {
			if e := folderpack.TrialRestore(ctx, path, pass); e != nil {
				err = fmt.Errorf("فشل اختبار الاستعادة. أوقفنا الإرسال وحذف النسخ السابقة: %w", e)
			}
		}
		var size int64
		if err == nil {
			var files []string
			files, err = folderpack.Files(path)
			for _, p := range files {
				fi, e := os.Stat(p)
				if e != nil {
					err = e
					break
				}
				size += fi.Size()
			}
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		defer m.save()
		defer j.record()
		delete(m.running, j.ID)
		if err != nil {
			j.Status = "failed"
			if ctx.Err() != nil {
				j.Status = "canceled"
			} else {
				m.report("files", "failed")
			}
			j.Error = err.Error()
			return
		}
		a := &Archive{id(), j.Name, j.ID, path, "", time.Now().Unix(), size, j.Encrypted, 0}
		if j.ProtectedDays > 0 {
			a.LockedUntil = time.Now().AddDate(0, 0, j.ProtectedDays).Unix()
		}
		m.Archives = append([]*Archive{a}, m.Archives...)
		j.Status = "success"
		j.SourceSize, j.PackedSize = j.Total, size
		if trial {
			j.VerifiedAt = time.Now().Unix()
		}
		m.report("files", "success")
		if e := m.queueAll(a, j.Devices); e != nil {
			j.Error = e.Error()
		}
		if j.Error == "" {
			m.prune(a, j.Keep)
		} else {
			m.report("transfer", "failed")
		}
	}()
	return nil
}
func (m *Manager) prune(a *Archive, keep int) {
	if keep <= 0 || m.running[a.Job] != nil || m.restoring {
		return
	}
	if a.From == "" {
		if j := m.job(a.Job); j == nil || j.Status != "success" {
			return
		}
	}
	now := time.Now().Unix()
	pinned := map[string]bool{}
	for _, t := range m.Transfers {
		if pending(t) {
			pinned[t.Archive] = true
		}
	}
	eligible := map[string]bool{}
	for _, prev := range m.Archives {
		if prev.Job == a.Job && prev.From == a.From && prev.LockedUntil <= now && !pinned[prev.ID] {
			eligible[prev.File] = true
		}
	}
	// PruneEligible orders snapshots by filename. A delayed receipt may be
	// older than the entire keep window. Protect it for this pass only,
	// without displacing newer backups or changing in-order retention.
	if a.From != "" && eligible[a.File] {
		newer := 0
		for file := range eligible {
			if file > a.File && filepath.Dir(file) == filepath.Dir(a.File) {
				newer++
				if newer >= keep {
					delete(eligible, a.File)
					break
				}
			}
		}
	}
	// Never prune before persisting the newly accepted archive and its lock.
	if err := m.save(); err != nil {
		return
	}
	if err := folderpack.PruneEligible(filepath.Dir(a.File), keep, eligible); err != nil {
		m.Error = err.Error()
		return
	}
	items := m.Archives[:0]
	for _, v := range m.Archives {
		if filepath.Dir(v.File) == filepath.Dir(a.File) {
			if _, e := os.Stat(v.File); os.IsNotExist(e) {
				continue
			}
		}
		items = append(items, v)
	}
	m.Archives = items
}

var validDevice = regexp.MustCompile("^[A-Z2-7]{7}(-[A-Z2-7]{7}){7}$")
