package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"dumpcat/internal/engine"
	"dumpcat/internal/folderpack"
	"dumpcat/internal/store"
	"dumpcat/internal/tasklog"
)

const bundleKind = "sql_bundle"

type heldBAK struct {
	path   string
	remove func() error
}

type nativeSet struct {
	mu    sync.Mutex
	files []heldBAK
}

func (h *nativeSet) hold(path string, remove func() error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.files = append(h.files, heldBAK{path, remove})
}

// No directory traversal or wildcard deletion. The SQL driver hands us
// callbacks for this run's completed BACKUP DATABASE commands only.
func (h *nativeSet) release(ctx context.Context, run *store.Run, enabled bool, lg *tasklog.Logger) error {
	if !enabled || run.Status != store.StatusSuccess || run.VerifyStatus != "ok" || len(run.Databases) == 0 || len(h.files) != len(run.Databases) {
		for _, f := range h.files {
			lg.Printf("تم الاحتفاظ بملف SQL Server: %s", f.path)
		}
		return nil
	}
	var failed error
	for _, f := range h.files {
		if err := ctx.Err(); err != nil {
			return errors.Join(failed, err)
		}
		if err := f.remove(); err != nil {
			lg.Printf("تعذّر حذف ملف النسخة المؤقت: %s: %v", f.path, err)
			failed = errors.Join(failed, err)
		}
	}
	return failed
}

func bundleIndex(dbs []store.DBEntry, files []store.BackupFile) (map[string]folderpack.BAK, error) {
	if len(files) == 0 || len(files) != len(dbs) {
		return nil, errors.New("لم يكتمل نسخ جميع القواعد")
	}
	index := make(map[string]folderpack.BAK, len(files))
	names := map[string]string{}
	for _, d := range dbs {
		if d.Name == "" || d.File == "" || names[d.File] != "" {
			return nil, errors.New("فهرس قواعد البيانات غير صالح")
		}
		names[d.File] = d.Name
	}
	for _, f := range files {
		if f.Kind != "bak" || f.Database == "" || names[f.Name] != f.Database || f.Size <= 0 || len(f.SHA256) != 64 {
			return nil, errors.New("ملف BAK غير مطابق للقاعدة")
		}
		index[f.Name] = folderpack.BAK{Size: f.Size, SHA256: f.SHA256}
		delete(names, f.Name)
	}
	return index, nil
}

// buildSQLBundle receives plain, checksummed BAKs in a private work area.
// The normal storage sink adds optional age encryption to the whole archive.
func buildSQLBundle(ctx context.Context, job *store.Job, run *store.Run, raw *dirSink, sink engine.Sink, work string) (int64, error) {
	members := raw.Files()
	index, err := bundleIndex(run.Databases, members)
	if err != nil {
		return 0, err
	}
	var size int64
	for _, m := range members {
		size += m.Size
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
	if err = folderpack.PackBAKs(ctx, raw.dir, p, index, level, job.Threads); err != nil {
		return 0, err
	}
	// Reject an unexpected member before a byte can leave this machine.
	if err = folderpack.CheckBAKs(ctx, p, index, ""); err != nil {
		return 0, err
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

// Authenticate the stored bytes, then check the contents of every member.
// In restore mode the verified BAKs are written under a new private directory.
func (s *restoreSource) readBundle(ctx context.Context, work, output string) ([]store.BackupFile, error) {
	if len(s.run.Files) != 1 || s.run.Method != store.MethodMSSQL {
		return nil, errors.New("فهرس الأرشيف غير صالح")
	}
	f := s.run.Files[0]
	name := strings.TrimSuffix(f.Name, ".age")
	ext := filepath.Ext(name)
	if f.Kind != bundleKind || len(f.SHA256) != 64 || !filepath.IsLocal(f.Name) || strings.ContainsAny(f.Name, "/\\:") || (ext != ".7z" && ext != ".zip") || s.run.Encrypted != (name != f.Name) {
		return nil, errors.New("ملف الأرشيف غير صالح")
	}
	b, err := json.Marshal(s.run.Meta["sql_bundle_files"])
	if err != nil {
		return nil, err
	}
	var files []store.BackupFile
	if err = json.Unmarshal(b, &files); err != nil {
		return nil, err
	}
	index, err := bundleIndex(s.run.Databases, files)
	if err != nil {
		return nil, err
	}
	input, done, err := s.Open(ctx, f)
	if err != nil {
		return nil, err
	}
	temp, err := os.CreateTemp(work, "checked-*"+ext)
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

func (r *Runner) checkBundleTargets(ctx context.Context, task *Task, run *store.Run, targets []*targetCtx, manifest []byte, work string, lg *tasklog.Logger) error {
	task.SetPhase("verify")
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
		if err := r.Store.UpdateLocation(t.loc); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// Both full and differential parts can be bundled independently. A private
// source exposes the original per-database names to the existing restore plan.
func (s *restoreSource) prepareSQL(ctx context.Context, work string) (engine.RestoreSource, error) {
	if s.run.Method != store.MethodMSSQL || len(s.run.Files) != 1 || s.run.Files[0].Kind != bundleKind {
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
