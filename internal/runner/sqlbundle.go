package runner

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"dumpcat/internal/engine"
	"dumpcat/internal/folderpack"
	"dumpcat/internal/storage"
	"dumpcat/internal/store"
	"dumpcat/internal/sysinfo"
	"dumpcat/internal/tasklog"
)

const bundleKind = "sql_bundle"

// Reserve a new leaf for this run. Neither cleanup nor UploadDir may
// operate on an existing backup or on an alias of the primary directory.
func reserveBundleDir(dir string) error {
	if err := os.MkdirAll(filepath.Dir(dir), 0750); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0750); err != nil {
		return fmt.Errorf("تعذّر إنشاء مجلد مستقل للأرشيف، راجع المسار وتكرار الوجهات: %w", err)
	}
	return nil
}

type heldBAK struct {
	path   string
	check  func() error
	remove func(context.Context) error
}

type nativeSet struct {
	mu    sync.Mutex
	files []heldBAK
}

func (h *nativeSet) hold(path string, check func() error, remove func(context.Context) error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.files = append(h.files, heldBAK{path, check, remove})
}

// No directory traversal or wildcard deletion. The SQL driver hands us
// callbacks for this run's completed BACKUP DATABASE commands only.
func (h *nativeSet) release(ctx context.Context, run *store.Run, enabled bool, lg *tasklog.Logger) error {
	if !enabled || run.Status != store.StatusSuccess || run.VerifyStatus != "ok" {
		for _, f := range h.files {
			lg.Printf("تم الاحتفاظ بملف SQL Server: %s", f.path)
		}
		return nil
	}
	if len(h.files) == 0 || len(h.files) != len(run.Databases) {
		return errors.New("عدد ملفات BAK لا يطابق عدد القواعد")
	}
	// Validate all local identities before removing even the first BAK.
	seen := map[string]bool{}
	for _, f := range h.files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if f.path == "" || seen[f.path] || f.check == nil || f.remove == nil {
			return errors.New("قائمة حذف ملفات BAK غير سليمة")
		}
		seen[f.path] = true
		if err := f.check(); err != nil {
			lg.Printf("أُلغي حذف المجموعة لعدم تطابق ملف BAK: %s: %v", f.path, err)
			return err
		}
	}
	for _, f := range h.files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := f.remove(ctx); err != nil {
			lg.Printf("توقف الحذف عند ملف BAK: %s: %v", f.path, err)
			return err
		}
	}
	return nil
}

func bundleIndex(dbs []store.DBEntry, files []store.BackupFile) (map[string]folderpack.BAK, error) {
	if len(files) == 0 || len(files) != len(dbs) {
		return nil, errors.New("لم يكتمل نسخ جميع القواعد")
	}
	index := make(map[string]folderpack.BAK, len(files))
	names := map[string]string{}
	seenDB, seenFile := map[string]bool{}, map[string]bool{}
	for _, d := range dbs {
		key := strings.ToLower(d.File)
		if d.Name == "" || seenDB[d.Name] || !folderpack.ValidBAKName(d.File) || seenFile[key] {
			return nil, errors.New("فهرس قواعد البيانات غير صالح")
		}
		seenDB[d.Name], seenFile[key] = true, true
		names[d.File] = d.Name
	}
	for _, f := range files {
		if f.Kind != "bak" || f.Database == "" || names[f.Name] != f.Database || f.Size <= 0 || !hexRe.MatchString(f.SHA256) {
			return nil, errors.New("ملف BAK غير مطابق للقاعدة")
		}
		index[f.Name] = folderpack.BAK{Size: f.Size, SHA256: f.SHA256}
		delete(names, f.Name)
	}
	return index, nil
}

type sqlPacker func(ctx context.Context, dir, dest string, files map[string]folderpack.BAK, level, workers int) error

// buildSQLBundle receives plain, checksummed BAKs in a private work area.
// The normal storage sink adds optional age encryption to the whole archive.
func buildSQLBundle(ctx context.Context, job *store.Job, run *store.Run, raw *dirSink, sink engine.Sink, work string, pack sqlPacker) (int64, error) {
	members := raw.Files()
	index, err := bundleIndex(run.Databases, members)
	if err != nil {
		return 0, err
	}
	var size int64
	for _, m := range members {
		size += m.Size
	}
	if err := sysinfo.CheckSpace(work, size); err != nil {
		return 0, err
	}
	level := 5
	switch job.CompressionLevel {
	case 1:
		level = 1
	case 3:
		level = 7
	case 4:
		level = 9
	}
	name := "OraxBAK-" + run.DirName + "." + job.Options.SQLBundle
	p := filepath.Join(work, name)
	if err = pack(ctx, raw.dir, p, index, level, job.Threads); err != nil {
		return 0, fmt.Errorf("فشل ضغط ملفات BAK: %w", err)
	}
	// Reject an unexpected member before a byte can leave this machine.
	if err = folderpack.CheckBAKs(ctx, p, index, ""); err != nil {
		return 0, fmt.Errorf("فشل التحقق من الأرشيف بعد الضغط: %w", err)
	}
	// These are verified, private staging duplicates, never SQL Server's
	// originals. Reclaim them before producing another large encrypted copy.
	defer os.Remove(p)
	for _, m := range members {
		if err := os.Remove(filepath.Join(raw.dir, m.Name)); err != nil {
			return 0, err
		}
	}
	in, err := os.Open(p)
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := sink.Create(name, engine.FileOpts{Kind: bundleKind})
	if err != nil {
		return 0, err
	}
	_, err = io.Copy(out, contextReader{ctx, in})
	if err = engine.Finish(out, err); err != nil {
		return 0, err
	}
	run.Meta["sql_bundle_files"] = members
	run.Compression = job.Options.SQLBundle
	return size, nil
}

func writeBundleManifest(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0640)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

type contextReader struct {
	ctx context.Context
	io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

func hasSQLBundle(files []store.BackupFile, meta map[string]any) bool {
	if _, ok := meta["sql_bundle_files"]; ok {
		return true
	}
	for _, f := range files {
		if f.Kind == bundleKind {
			return true
		}
	}
	return false
}

// Check the same catalog constraints during disaster recovery and restore.
func sqlBundleMetadata(run *store.Run) ([]store.BackupFile, map[string]folderpack.BAK, error) {
	if len(run.Files) != 1 || run.Method != store.MethodMSSQL {
		return nil, nil, errors.New("فهرس الأرشيف غير صالح")
	}
	f := run.Files[0]
	name := strings.TrimSuffix(f.Name, ".age")
	ext := filepath.Ext(name)
	if f.Kind != bundleKind || f.Size <= 0 || !hexRe.MatchString(f.SHA256) ||
		!filepath.IsLocal(f.Name) || strings.ContainsAny(f.Name, "/\\:") ||
		(ext != ".7z" && ext != ".zip") || ext != "."+run.Compression || run.Encrypted != (name != f.Name) {
		return nil, nil, errors.New("ملف الأرشيف غير صالح")
	}
	b, err := json.Marshal(run.Meta["sql_bundle_files"])
	if err != nil {
		return nil, nil, err
	}
	var files []store.BackupFile
	if err = json.Unmarshal(b, &files); err != nil {
		return nil, nil, err
	}
	index, err := bundleIndex(run.Databases, files)
	return files, index, err
}

// Authenticate the stored bytes, then check the contents of every member.
// In restore mode the verified BAKs are written under a new private directory.
func (s *restoreSource) readBundle(ctx context.Context, work, output string) ([]store.BackupFile, error) {
	files, index, err := sqlBundleMetadata(s.run)
	if err != nil {
		return nil, err
	}
	sizes := []int64{s.run.Files[0].Size}
	if output != "" {
		for _, member := range files {
			sizes = append(sizes, member.Size)
		}
	}
	if err := sysinfo.CheckSpace(work, sizes...); err != nil {
		return nil, err
	}
	input, done, err := s.Open(ctx, s.run.Files[0])
	if err != nil {
		return nil, err
	}
	temp, err := os.CreateTemp(work, "checked-*."+s.run.Compression)
	if err != nil {
		done(false)
		return nil, err
	}
	defer os.Remove(temp.Name())
	_, err = io.Copy(temp, contextReader{ctx, input})
	err = errors.Join(err, temp.Close())
	err = errors.Join(err, done(err == nil))
	if err != nil {
		return nil, err
	}
	if err = folderpack.CheckBAKs(ctx, temp.Name(), index, output); err != nil {
		return nil, err
	}
	return files, nil
}

// Keep the exact manifest digest in the local catalog only. The manifest
// cannot include its own digest. Fresh imports pin the bytes they actually read.
const bundleManifestDigest = "sql_bundle_manifest_sha256"

func rememberBundleManifest(run *store.Run, data []byte) {
	sum := sha256.Sum256(data)
	run.Meta[bundleManifestDigest] = hex.EncodeToString(sum[:])
}

// Re-check the recovery index during independent verification as well as
// during backup. Restore can still use the local catalog if the index is lost.
func verifyBundleManifest(ctx context.Context, run *store.Run, b storage.Backend, loc *store.RunLocation) error {
	rc, err := b.Open(ctx, loc.Path+"/manifest.json")
	if err != nil {
		return fmt.Errorf("تعذّرت قراءة فهرس الأرشيف: %w", err)
	}
	defer rc.Close()
	input := contextReader{ctx, rc}
	invalid := errors.New("فهرس الأرشيف لا يطابق النسخة المسجلة")
	if digest, ok := run.Meta[bundleManifestDigest]; ok {
		want, _ := digest.(string)
		if !hexRe.MatchString(want) {
			return invalid
		}
		h := sha256.New()
		if _, err = io.Copy(h, input); err != nil {
			return err
		}
		if hex.EncodeToString(h.Sum(nil)) != want {
			return invalid
		}
		return nil
	}

	// Earlier bundles have no locally pinned digest. Match the identity,
	// differential chain, archive and the per-database checksums instead.
	var m store.Manifest
	dec := json.NewDecoder(input)
	if err = dec.Decode(&m); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF || validateManifest(&m) != nil ||
		m.Format != store.ManifestFormat && m.Format != store.LegacyManifestFormat ||
		m.UUID != run.UUID || m.Method != run.Method || m.Type != run.Type ||
		m.ParentUUID != run.ParentUUID || m.BaseUUID != run.BaseUUID ||
		m.Compression != run.Compression || m.JobUUID != run.JobUUID ||
		!slices.Equal(m.Files, run.Files) || !slices.Equal(m.Databases, run.Databases) {
		return invalid
	}
	other := *run
	other.Meta = m.Meta
	_, a, err := sqlBundleMetadata(run)
	if err != nil {
		return err
	}
	_, z, err := sqlBundleMetadata(&other)
	if err != nil || !maps.Equal(a, z) {
		return invalid
	}
	return nil
}

func (r *Runner) checkBundleTargets(ctx context.Context, task *Task, run *store.Run, targets []*targetCtx, manifest []byte, work string, lg *tasklog.Logger) error {
	task.SetPhase("verify")
	if _, _, err := sqlBundleMetadata(run); err != nil {
		return err
	}
	rememberBundleManifest(run, manifest)
	for _, t := range targets {
		if t.loc.Status != store.LocOK {
			continue
		}
		err := func() error {
			rc, err := t.backend.Open(ctx, t.loc.Path+"/manifest.json")
			if err != nil {
				return err
			}
			got, err := io.ReadAll(io.LimitReader(rc, int64(len(manifest))+1))
			rc.Close()
			if err != nil {
				return err
			}
			if !bytes.Equal(got, manifest) {
				return errors.New("فهرس النسخة المحفوظة غير مطابق")
			}
			src := &restoreSource{r: r, task: task, run: run, loc: t.loc, backend: t.backend, pass: run.Passphrase, lg: lg}
			_, err = src.readBundle(ctx, work, "")
			return err
		}()
		if err != nil {
			lg.Printf("فشل فحص الأرشيف في %s: %v", t.st.Name, err)
			t.loc.Status, t.loc.Error = store.LocFailed, err.Error()
		} else {
			lg.Printf("تم التحقق من الأرشيف وبصمات %d ملف BAK في %s", len(run.Databases), t.st.Name)
		}
		if e := r.Store.RecordCopyCheck(t.loc.ID, t.loc.Error); e != nil {
			return e
		}
		if err := r.Store.UpdateLocation(t.loc); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// Both full and differential parts can be bundled independently. A private
// source exposes the original per-database names to the existing restore plan.
func (s *restoreSource) prepareSQL(ctx context.Context, work string) (engine.RestoreSource, error) {
	if !hasSQLBundle(s.run.Files, s.run.Meta) {
		return s, nil
	}
	dir, err := os.MkdirTemp(work, "sql-part-*")
	if err != nil {
		return nil, err
	}
	files, err := s.readBundle(ctx, dir, filepath.Join(dir, "bak"))
	if err != nil {
		return nil, fmt.Errorf("تعذّر فتح أرشيف النسخة %d: %w", s.run.ID, err)
	}
	local, err := s.r.Storage.Get(&store.Storage{Type: "local", Config: map[string]string{"path": dir}})
	if err != nil {
		return nil, err
	}
	part := *s.run
	part.Files = files
	loc := *s.loc
	loc.Path = "bak"
	return &restoreSource{r: s.r, task: s.task, run: &part, backend: local, loc: &loc, lg: s.lg}, nil
}
