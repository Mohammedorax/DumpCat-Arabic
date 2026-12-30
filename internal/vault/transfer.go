package vault

import (
	"context"
	"crypto/sha256"
	"dumpcat/internal/folderpack"
	"dumpcat/internal/peer"
	"dumpcat/internal/sysinfo"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

var safeID = regexp.MustCompile("^[0-9a-f]{32}$")
var hashID = regexp.MustCompile("^[0-9a-f]{64}$")
var archiveName = regexp.MustCompile(`^dc-[0-9]{8}T[0-9]{6}\.[0-9]{9}Z-[0-9a-f]{16}\.(zip|7z|dcsnap|vol)$`)

type part struct {
	Path, Hash string
	Size       int64
}
type offer struct {
	ID, Name, Job, File string
	Encrypted           bool
	Parts               []part
}

func (m *Manager) out(k string) string { return filepath.Join(m.root, "sync", k, "out") }
func (m *Manager) in(k string) string  { return filepath.Join(m.root, "sync", k, "in") }
func clean(dir, k string) {
	if !safeID.MatchString(k) {
		return
	}
	os.Remove(filepath.Join(dir, k+".json"))
	os.RemoveAll(filepath.Join(dir, k))
}
func read(dir, file string, v any) error {
	root, e := os.OpenRoot(dir)
	if e != nil {
		return e
	}
	defer root.Close()
	f, e := root.Open(file)
	if e != nil {
		return e
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() > 32<<20 {
		return errors.New("invalid control file")
	}
	return json.NewDecoder(io.LimitReader(f, 32<<20)).Decode(v)
}
func put(dir, file string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	if len(b) > 32<<20 {
		return errors.New("قائمة النقل كبيرة جدًا")
	}
	if old, err := os.ReadFile(filepath.Join(dir, file)); err == nil && string(b) == string(old) {
		return nil
	}
	tmp, e := os.CreateTemp(dir, ".syncthing.dcv-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	_, e = tmp.Write(b)
	if e == nil {
		e = tmp.Sync()
	}
	if err := tmp.Close(); e == nil {
		e = err
	}
	if e != nil {
		return e
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, file))
}

type stream struct {
	ctx context.Context
	r   io.Reader
}

func (s stream) Read(b []byte) (int, error) {
	if e := s.ctx.Err(); e != nil {
		return 0, e
	}
	return s.r.Read(b)
}
func checksum(ctx context.Context, src string) (part, error) {
	f, e := os.Open(src)
	if e != nil {
		return part{}, e
	}
	defer f.Close()
	h := sha256.New()
	size, e := io.Copy(h, stream{ctx, f})
	return part{Hash: fmt.Sprintf("%x", h.Sum(nil)), Size: size}, e
}
func copyPart(ctx context.Context, root, name, dest string, p part) error {
	r, e := os.OpenRoot(root)
	if e != nil {
		return e
	}
	defer r.Close()
	f, e := r.Open(name)
	if e != nil {
		return e
	}
	defer f.Close()
	if fi, e := f.Stat(); e != nil || !fi.Mode().IsRegular() || fi.Size() != p.Size {
		return errors.New("حجم غير مطابق")
	}
	dir := filepath.Dir(dest)
	if e = os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	if err := sysinfo.CheckSpace(dir, p.Size); err != nil {
		return err
	}
	temp, e := os.CreateTemp(dir, ".syncthing.dcv-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(temp.Name())
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(temp, h), stream{ctx, f})
	if e == nil {
		e = temp.Sync()
	}
	if ce := temp.Close(); e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	if n != p.Size || fmt.Sprintf("%x", h.Sum(nil)) != p.Hash {
		return errors.New("فشل تطابق البصمة")
	}
	return os.Rename(temp.Name(), dest)
}
func describe(ctx context.Context, k string, a Archive) (offer, error) {
	o := offer{k, a.Name, a.Job, filepath.Base(a.File), a.Encrypted, nil}
	files, e := folderpack.Files(a.File)
	if e != nil {
		return o, e
	}
	for _, file := range files {
		p, e := checksum(ctx, file)
		if e != nil {
			return o, e
		}
		rel, e := filepath.Rel(filepath.Dir(a.File), file)
		if e != nil || !filepath.IsLocal(rel) {
			return o, errors.New("invalid path")
		}
		p.Path = filepath.ToSlash(rel)
		o.Parts = append(o.Parts, p)
	}
	if strings.HasSuffix(o.File, ".vol") {
		if err := o.checkIndex(filepath.Dir(a.File), o.File); err != nil {
			return o, err
		}
	}
	return o, nil
}

// Read only the small manifest. Each payload has already been hashed by
// describe, or will be checked against the same offer when copied.
func (o offer) checkIndex(dir, name string) error {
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
	data, err := io.ReadAll(io.LimitReader(f, (2<<20)+1))
	if err != nil {
		return err
	}
	n := len(o.Parts) - 1
	index := o.Parts[n]
	if int64(len(data)) != index.Size || fmt.Sprintf("%x", sha256.Sum256(data)) != index.Hash {
		return errors.New("تغيّر فهرس الأجزاء أثناء النقل")
	}
	sizes, hashes := make([]int64, n), make([]string, n)
	for i, p := range o.Parts[:n] {
		sizes[i], hashes[i] = p.Size, p.Hash
	}
	return folderpack.CheckVolumeIndex(data, sizes, hashes)
}
func (o offer) valid() bool {
	if !safeID.MatchString(o.ID) || !safeID.MatchString(o.Job) || !archiveName.MatchString(o.File) || len(o.Name) > 512 || len(o.Parts) == 0 {
		return false
	}
	volumes := strings.HasSuffix(o.File, ".vol")
	if volumes && (len(o.Parts) < 2 || len(o.Parts) > 10001 || o.Encrypted) {
		return false
	}
	for i, p := range o.Parts {
		if p.Size < 0 || !hashID.MatchString(p.Hash) {
			return false
		}
		if i == len(o.Parts)-1 {
			return p.Path == o.File && (!volumes || p.Size <= 2<<20)
		}
		if volumes {
			if p.Path != fmt.Sprintf("%s.%03d", o.File, i+1) || p.Size < 1 || p.Size > 4096<<20 {
				return false
			}
			continue
		}
		if !strings.HasSuffix(o.File, ".dcsnap") || !strings.HasPrefix(p.Path, "objects/") || !strings.HasSuffix(p.Path, ".dcchunk") || !hashID.MatchString(strings.TrimSuffix(strings.TrimPrefix(p.Path, "objects/"), ".dcchunk")) {
			return false
		}
	}
	return false
}
func (m *Manager) tickDevice(d *Device, e *peer.Engine) {
	k := d.ID
	on, conn, err := e.Status(k)
	m.mu.Lock()
	if m.engine != e || m.device(k) != d {
		m.mu.Unlock()
		return
	}
	d.Online = on
	d.Connection = conn
	if err != nil {
		d.Connection = err.Error()
	}
	m.branches(d)
	active := m.nextTransfer(k, time.Now().Unix())
	receive := m.Mode != "send"
	send := m.Mode != "receive"
	dir := m.Receive
	m.mu.Unlock()
	if active != nil && send {
		if er := m.send(e, k, active); er != nil {
			m.mu.Lock()
			if pending(active) && active.Status != "paused" {
				active.deferRetry(time.Now(), er)
				m.save()
				if active.RetryAt == 0 {
					m.report("transfer", "failed")
				}
			}
			m.mu.Unlock()
		}
	}
	if !receive {
		return
	}
	entries, _ := os.ReadDir(m.in(k))
	for _, f := range entries {
		name := f.Name()
		if len(name) != 37 || !strings.HasSuffix(name, ".json") || !safeID.MatchString(name[:32]) {
			continue
		}
		var o offer
		if read(m.in(k), name, &o) != nil || !o.valid() || o.ID != name[:32] {
			continue
		}
		if er := m.receive(k, dir, o); er != nil {
			m.mu.Lock()
			m.Error = er.Error()
			m.mu.Unlock()
		}
	}
}
func (m *Manager) send(e *peer.Engine, k string, t *Transfer) error {
	m.mu.Lock()
	if !pending(t) || t.Status == "paused" {
		m.mu.Unlock()
		return nil
	}
	a := m.archive(t.Archive)
	m.mu.Unlock()
	if a == nil {
		return errors.New("النسخة المحلية غير متوفرة")
	}
	out, in := m.out(k), m.in(k)
	var o offer
	if read(out, t.ID+".json", &o) != nil {
		var err error
		o, err = describe(m.ctx, t.ID, *a)
		if err != nil {
			return err
		}
		if !o.valid() {
			return errors.New("بيانات النسخة غير صالحة")
		}
		m.mu.Lock()
		if !pending(t) || t.Status == "paused" {
			m.mu.Unlock()
			return nil
		}
		err = put(out, t.ID+".json", o)
		m.mu.Unlock()
		if err != nil {
			return err
		}
		e.Scan(k)
	}
	if !o.valid() || o.ID != t.ID || o.Job != a.Job || o.File != filepath.Base(a.File) {
		return errors.New("بيانات الإرسال غير مطابقة")
	}
	var ack string
	if read(in, t.ID+".ok", &ack) == nil && ack == o.Parts[len(o.Parts)-1].Hash {
		m.mu.Lock()
		defer m.mu.Unlock()
		if !pending(t) || t.Status == "paused" || m.engine != e {
			return nil
		}
		before := *t
		t.Status = "received"
		t.Error, t.Attempts, t.RetryAt = "", 0, 0
		t.Done = t.Total
		if err := m.save(); err != nil {
			*t = before
			return err
		}
		m.report("transfer", "success")
		clean(out, t.ID)
		if j := m.job(a.Job); j != nil {
			m.prune(a, j.Keep)
			m.save()
		}
		return nil
	}
	var need []string
	if read(in, t.ID+".need", &need) != nil {
		m.mu.Lock()
		if t.Status == "queued" {
			t.Status = "waiting"
			m.save()
		}
		m.mu.Unlock()
		return nil
	}
	wanted := map[string]bool{}
	for _, x := range need {
		wanted[x] = true
	}
	for _, p := range o.Parts {
		if !wanted[p.Hash] {
			continue
		}
		dest := filepath.Join(out, t.ID, p.Hash)
		if fi, err := os.Stat(dest); err == nil && fi.Size() == p.Size {
			continue
		}
		m.mu.Lock()
		stop := !pending(t) || t.Status == "paused" || m.engine != e
		m.mu.Unlock()
		if stop {
			return nil
		}
		if err := copyPart(m.ctx, filepath.Dir(a.File), filepath.FromSlash(p.Path), dest, p); err != nil {
			return err
		}
	}
	done, total, _ := e.Progress(k)
	m.mu.Lock()
	defer m.mu.Unlock()
	if t.Status == "canceled" || t.Status == "paused" {
		clean(out, t.ID)
		return nil
	}
	if !pending(t) || t.Status == "paused" {
		return nil
	}
	if t.Status != "sending" {
		t.Status = "sending"
		m.save()
		e.Scan(k)
	}
	if total > 0 {
		t.Done = min(done, t.Total)
	}
	return nil
}

// waitingForParts is only a negative hint for large batches. Never
// acknowledge a part from a directory listing. Confirm a suspected gap
// with Stat (including on case-insensitive filesystems) and fall back to
// the normal checks if enumeration fails or an invalid digest is found.
func waitingForParts(in, id string, requested []string) bool {
	root, err := os.OpenRoot(in)
	if err != nil {
		return false
	}
	defer root.Close()
	f, err := root.Open(id)
	if err != nil {
		return false
	}
	defer f.Close()
	// Bound the work even if unrelated files fill the incoming directory.
	names, err := f.Readdirnames(len(requested) + 1)
	if err != nil || len(names) > len(requested) {
		return false
	}
	present := make(map[string]bool, len(names))
	for _, name := range names {
		present[name] = true
	}
	for _, h := range requested {
		if !hashID.MatchString(h) {
			return false
		}
		if !present[h] {
			_, err := root.Stat(filepath.Join(id, h))
			return os.IsNotExist(err)
		}
	}
	return false
}

func (m *Manager) receive(k, dir string, o offer) error {
	out, in := m.out(k), m.in(k)
	final := o.Parts[len(o.Parts)-1]
	aid := k + "-" + o.ID
	m.mu.Lock()
	existing := m.archive(aid)
	if existing != nil {
		a := *existing
		m.mu.Unlock()
		if a.Job != o.Job || filepath.Base(a.File) != o.File || a.Encrypted != o.Encrypted {
			return errors.New("تعارض مع بيانات النسخة المستلمة")
		}
		var receipt string
		if err := read(out, o.ID+".ok", &receipt); err == nil {
			if receipt != final.Hash {
				return errors.New("تعارض مع تأكيد الاستلام السابق")
			}
			return nil
		} else if !os.IsNotExist(err) {
			return err
		}
		// Regenerate a lost receipt only after reading the actual archive.
		got, err := describe(m.ctx, o.ID, a)
		if err != nil {
			return err
		}
		if !slices.Equal(got.Parts, o.Parts) {
			return errors.New("الأجزاء المستلمة لا تطابق بيانات النقل")
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.archive(aid) != existing || m.device(k) == nil || !m.Enabled || m.Mode == "send" {
			return nil
		}
		return put(out, o.ID+".ok", final.Hash)
	}
	m.mu.Unlock()
	dest := filepath.Join(dir, k, o.Job)
	var requested []string
	if read(out, o.ID+".need", &requested) != nil {
		requested = []string{}
		for _, p := range o.Parts {
			target := filepath.Join(dest, filepath.FromSlash(p.Path))
			if got, err := checksum(m.ctx, target); err != nil || got.Hash != p.Hash {
				requested = append(requested, p.Hash)
			}
		}
		if err := put(out, o.ID+".need", requested); err != nil {
			return err
		}
	}
	for i, h := range requested {
		// Probe the first few directly so a newly started transfer avoids
		// enumerating its directory on each poll.
		if i == 8 && len(requested) >= 64 && len(requested) <= 10001 && waitingForParts(in, o.ID, requested) {
			return nil
		}
		if !hashID.MatchString(h) {
			return errors.New("invalid digest")
		}
		if _, err := os.Stat(filepath.Join(in, o.ID, h)); err != nil {
			return nil
		}
	}
	// Retention may have removed a shared chunk since the initial request.
	// Once the requested batch is here, ask for any newly missing files,
	// including the volume index. Never acknowledge an incomplete batch.
	wanted := make(map[string]bool, len(requested))
	for _, h := range requested {
		wanted[h] = true
	}
	initial := len(requested)
	for _, p := range o.Parts {
		if wanted[p.Hash] {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dest, filepath.FromSlash(p.Path))); os.IsNotExist(err) {
			requested = append(requested, p.Hash)
			wanted[p.Hash] = true
		} else if err != nil {
			return err
		}
	}
	if len(requested) != initial {
		return put(out, o.ID+".need", requested)
	}
	// Reject an inconsistent offer before writing even one part into the
	// archive directory. A corrected transfer can then reuse the same path.
	if strings.HasSuffix(o.File, ".vol") {
		indexDir, indexName := dest, o.File
		if wanted[final.Hash] {
			indexDir, indexName = in, filepath.Join(o.ID, final.Hash)
		}
		if err := o.checkIndex(indexDir, indexName); err != nil {
			return err
		}
	}
	var total int64
	for _, p := range o.Parts {
		total += p.Size
		target := filepath.Join(dest, filepath.FromSlash(p.Path))
		if got, err := checksum(m.ctx, target); err == nil && got.Hash == p.Hash {
			continue
		}
		if _, err := os.Lstat(target); err == nil {
			return errors.New("رُفض استبدال ملف مؤرشف بمحتوى مختلف")
		}
		if err := copyPart(m.ctx, in, filepath.Join(o.ID, p.Hash), target, p); err != nil {
			return err
		}
	}
	file := filepath.Join(dest, o.File)
	files, err := folderpack.Files(file)
	if err != nil {
		return err
	}
	if len(files) != len(o.Parts) {
		return errors.New("قائمة أجزاء غير مكتملة")
	}
	for i, path := range files {
		if path != filepath.Join(dest, filepath.FromSlash(o.Parts[i].Path)) {
			return errors.New("ملفات غير متطابقة")
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.device(k) == nil || !m.Enabled || m.Mode == "send" {
		return nil
	}
	a := &Archive{aid, o.Name, o.Job, file, k, time.Now().Unix(), total, o.Encrypted, 0}
	m.Archives = append([]*Archive{a}, m.Archives...)
	if err = m.save(); err != nil {
		m.Archives = m.Archives[1:]
		return err
	}
	m.report("receive", "success")
	if err = put(out, o.ID+".ok", final.Hash); err != nil {
		return err
	}
	m.prune(a, m.Retention)
	return m.save()
}
