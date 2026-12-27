package runner

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dumpcat/internal/storage"
	"dumpcat/internal/store"
	"dumpcat/internal/tasklog"
)

// Check before creating any directory. The configured root may alias the
// source through an existing Windows junction or a different spelling.
func checkCopyDestination(source, dest string) error {
	info, err := os.Stat(source)
	if err != nil {
		return err
	}
	for dir := dest; ; dir = filepath.Dir(dir) {
		parent, err := os.Stat(dir)
		if err != nil && !os.IsNotExist(err) {
			return err
		}
		if err == nil && os.SameFile(info, parent) {
			return errors.New("اختر وجهة خارج مجلد النسخة الأصلية")
		}
		if filepath.Dir(dir) == dir {
			return nil
		}
	}
}

// StartCopy replicates an existing backup to another storage.
func (r *Runner) StartCopy(runID, storageID int64) error {
	if err := r.beginStart(); err != nil {
		return err
	}
	defer r.endStart()
	run, err := r.Store.GetRun(runID)
	if err != nil {
		return err
	}
	if run.Status != store.StatusSuccess && run.Status != store.StatusPartial {
		return errors.New("only successful backups can be copied")
	}
	dst, err := r.Store.GetStorage(storageID)
	if err != nil {
		return fmt.Errorf("target storage: %w", err)
	}
	task, ctx, err := r.reserveRunTask("copy", runID, "Copy "+run.JobName+" "+run.DirName+" → "+dst.Name)
	if err != nil {
		return err
	}
	if r.Store.LocationExists(runID, storageID) {
		r.removeTask(task)
		return errors.New("the backup is already on this storage")
	}
	release := r.useRuns(runID)
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		defer release()
		defer r.removeTask(task)
		lg, err := tasklog.Open(r.RunLogPath(runID))
		if err != nil {
			lg = tasklog.Discard()
		}
		defer lg.Close()
		if err := r.copyRun(ctx, task, run, dst, lg); err != nil {
			lg.Printf("Copy to %s FAILED: %v", dst.Name, err)
		}
	}()
	return nil
}

func (r *Runner) copyRun(ctx context.Context, task *Task, run *store.Run, dst *store.Storage, lg *tasklog.Logger) error {
	lg.Printf("=== COPY TO %s ===", dst.Name)
	srcLoc, srcB, err := r.pickLocation(run, 0)
	if err != nil {
		return err
	}
	dstB, err := r.Storage.Get(dst)
	if err != nil {
		return err
	}
	rel := run.RelDir()
	replacingFailed := false
	for _, l := range run.Locations { // drop stale failed attempts on this storage
		if l.StorageID != nil && *l.StorageID == dst.ID && l.Status != store.LocOK {
			replacingFailed = replacingFailed || l.Status == store.LocFailed
			if err := r.Store.DeleteLocation(l.ID); err != nil {
				return err
			}
		}
	}
	sid := dst.ID
	loc := &store.RunLocation{RunID: run.ID, StorageID: &sid, StorageName: dst.Name, StorageType: dst.Type, Path: rel, Status: store.LocUploading}
	if err := r.Store.AddUploadLocation(loc, dst); err != nil {
		return err
	}
	owned := false
	fail := func(err error) error {
		loc.Status, loc.Error = store.LocFailed, err.Error()
		err = errors.Join(err, r.Store.UpdateLocation(loc), r.Store.RefreshCopyChecks(run.ID))
		if !owned {
			return err
		}
		dctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		_ = dstB.DeleteDir(dctx, rel)
		cancel()
		return err
	}
	var total int64
	for _, f := range run.Files {
		total += f.Size
	}
	task.SetEstimate(total)
	start := time.Now()
	// a local source can be uploaded directly; otherwise stage a local copy
	srcDir := ""
	if srcB.IsLocal() {
		srcDir = srcB.LocalPath(srcLoc.Path)
	} else {
		task.SetPhase("download")
		tmp, err := r.privateWork("copy", run.ID)
		if err != nil {
			return fail(err)
		}
		defer os.RemoveAll(tmp)
		srcDir = filepath.Join(tmp, "files")
		if err := os.MkdirAll(srcDir, 0o750); err != nil {
			return fail(err)
		}
		names := append([]string{"manifest.json"}, fileNames(run.Files)...)
		for _, n := range names {
			lg.Printf("Downloading %s from %s", n, srcLoc.StorageName)
			if err := srcB.Download(ctx, srcLoc.Path+"/"+n, filepath.Join(srcDir, n), &storage.Op{Log: lg}); err != nil {
				return fail(fmt.Errorf("download %s: %w", n, err))
			}
		}
	}
	task.SetPhase("upload")
	if dstB.IsLocal() {
		if srcB.IsLocal() {
			if err := checkCopyDestination(srcDir, dstB.LocalPath(rel)); err != nil {
				return fail(err)
			}
		}
		if err := reserveBundleDir(dstB.LocalPath(rel)); err != nil {
			return fail(err)
		}
		owned = true
	}
	if srcB.IsLocal() {
		if err := checkRunDirectory(ctx, run, srcLoc, srcB); err != nil {
			return fail(err)
		}
	}
	if err := dstB.UploadDir(ctx, srcDir, rel, &storage.Op{Log: lg, OnProgress: task.SetUploadPct}); err != nil {
		return fail(err)
	}
	if err := verifyRemote(ctx, dstB, rel, run.Files); err != nil {
		return fail(err)
	}
	data, err := dstB.ReadFile(ctx, rel+"/manifest.json")
	if err != nil {
		return fail(fmt.Errorf("manifest.json: %w", err))
	}
	var manifest store.Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return fail(err)
	}
	if manifest.DirName == "" {
		manifest.DirName = run.DirName
	}
	if manifest.Format != store.ManifestFormat && manifest.Format != store.LegacyManifestFormat {
		return fail(errors.New("صيغة فهرس النسخة غير معروفة"))
	}
	if err := validateManifest(&manifest); err != nil {
		return fail(err)
	}
	if manifest.UUID != run.UUID || !sameFiles(manifest.Files, run.Files) {
		return fail(errors.New("لا يطابق فهرس الوجهة النسخة الأصلية"))
	}
	if (!run.Encrypted || run.Passphrase != "") && hasExpectedDigests(run.Files) {
		task.SetPhase("verify")
		for _, f := range run.Files {
			if err := r.verifyFile(ctx, task, run, loc, dstB, f); err != nil {
				return fail(err)
			}
		}
		if err := r.Store.RecordCopyCheck(loc.ID, ""); err != nil {
			return fail(err)
		}
	}
	loc.Status, loc.SizeBytes, loc.Error = store.LocOK, run.SizeBytes, ""
	if err := r.Store.UpdateLocation(loc); err != nil {
		return err
	}
	if err := r.Store.RefreshCopyChecks(run.ID); err != nil {
		return err
	}
	// A copied archive cannot resolve a SQL cleanup or cancellation warning.
	if replacingFailed && run.Status == store.StatusPartial && run.JobID != nil && strings.HasSuffix(run.Error, " storages failed") {
		job, jobErr := r.Store.GetJob(*run.JobID)
		fresh, loadErr := r.Store.GetRun(run.ID)
		if jobErr == nil && loadErr == nil && fresh.VerifyStatus == "ok" && len(job.Targets) > 0 {
			for _, target := range job.Targets {
				if hasOKLocation(fresh, target.StorageID) == nil {
					return nil
				}
			}
			fresh.Status, fresh.Error = store.StatusSuccess, ""
			if err := r.Store.UpdateRun(fresh); err != nil {
				return err
			}
		}
	}
	lg.Printf("Copy to %s OK in %s", dst.Name, humanDuration(time.Since(start)))
	return nil
}

func fileNames(files []store.BackupFile) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.Name
	}
	return out
}
