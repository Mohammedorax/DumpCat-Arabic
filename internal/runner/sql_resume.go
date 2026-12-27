package runner

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"

	"dumpcat/internal/folderpack"
	"dumpcat/internal/pipeline"
	"dumpcat/internal/store"
	"dumpcat/internal/tasklog"
)

// Bind automatic replay to the selected sources, job, encryption and targets.
// Store just a digest, not another copy of secrets. Ignore server version
// and datadir, which are updated by normal server inspection.
func (r *Runner) sqlPlan(job *store.Job) (string, error) {
	if job.Method != store.MethodMSSQL {
		return "", nil
	}
	server, err := r.Store.GetServer(job.ServerID)
	if err != nil {
		return "", err
	}
	v := []any{"sql-restart-v1", job, server.Engine, server.Host, server.Port, server.Username, server.BackupDir, server.BackupDirLocal, server.AgentID, server.WGPeerID, server.TLSMode}
	for _, t := range job.Targets {
		st, e := r.Store.GetStorage(t.StorageID)
		if e != nil {
			return "", e
		}
		v = append(v, st.ID, st.Type, st.Config)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(b)), nil
}

func (r *Runner) recoverSQLBackups() {
	list, err := r.Store.InterruptedSQL()
	if err != nil {
		log.Printf("SQL recovery: %v", err)
		return
	}
	for _, p := range list {
		run, e := r.Store.GetRun(p.ID)
		if e != nil {
			log.Printf("SQL recovery #%d: %v", p.ID, e)
			continue
		}
		if err := r.resumeSQL(run, p); err != nil {
			msg := fmt.Sprintf("تعذّر الاستئناف التلقائي. حُفظت ملفات BAK للمراجعة. %v", err)
			log.Printf("SQL recovery #%d: %s", p.ID, msg)
			if e := r.Store.StopSQLRestart(p, msg); e != nil {
				log.Printf("SQL recovery status: %v", e)
			}
		}
	}
}

func (r *Runner) resumeSQL(run *store.Run, p store.SQLRestart) error {
	if run.JobID == nil || run.ServerID == nil || p.Attempts >= 3 || run.Method != store.MethodMSSQL ||
		(run.Type != store.TypeFull && run.Type != store.TypeDifferential) {
		return errors.New("المهمة غير متاحة أو بلغت الحد الأقصى للاستئناف")
	}
	job, err := r.Store.GetJob(*run.JobID)
	if err != nil {
		return err
	}
	plan, err := r.sqlPlan(job)
	if err != nil {
		return err
	}
	if plan == "" || plan != p.Plan || job.UUID != run.JobUUID || job.ServerID != *run.ServerID || job.Encrypt && (job.Passphrase == "" || job.Passphrase != run.Passphrase) {
		return errors.New("تغيّرت المهمة أو الخادم أو وجهات الحفظ")
	}
	if job.Options.PreCommand != "" && run.Status != store.StatusQueued {
		return errors.New("لا يمكن تكرار أمر ما قبل النسخ بأمان")
	}
	r.mu.Lock()
	if r.tasks[fmt.Sprintf("backup:%d", run.ID)] != nil {
		r.mu.Unlock()
		return nil // This exact run already has a worker.
	}
	if r.jobRunning[job.ID] {
		r.mu.Unlock()
		return ErrJobRunning
	}
	if r.draining {
		r.mu.Unlock()
		return ErrUpdating
	}
	r.jobRunning[job.ID] = true
	r.mu.Unlock()
	finish, err := r.claimDesktopBackup(job, run.Type, run.Trigger, run.StartedAt)
	if err == nil {
		err = r.Store.ClaimSQLRestart(p)
	}
	if err != nil {
		if finish != nil {
			finish(false)
		}
		r.mu.Lock()
		delete(r.jobRunning, job.ID)
		r.mu.Unlock()
		return err
	}
	for _, l := range run.Locations {
		log.Printf("SQL recovery #%d: retained previous path on storage #%d: %s", run.ID, l.ID, l.Path)
	}
	run.Locations = nil
	run.Status, run.Error, run.VerifyStatus, run.VerifyMsg = store.StatusQueued, "", "", ""
	run.FinishedAt, run.VerifiedAt = nil, nil
	run.Files, run.Meta = nil, map[string]any{}
	run.Compression = pipeline.NormalizeCompression(job.Compression)
	run.RawBytes, run.SizeBytes = 0, 0
	r.launchBackup(run, job, folderpack.PackBAKs, finish, p.Attempts+1)
	return nil
}

func (r *Runner) launchBackup(run *store.Run, job *store.Job, pack sqlPacker, finish func(bool), attempt int) {
	task, ctx := r.addTask("backup", run.ID, job.ID, job.Name)
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		defer r.removeTask(task)
		if finish != nil {
			defer func() { finish(run.Status == store.StatusSuccess) }()
		}
		if job.Method == store.MethodMSSQL {
			defer func() {
				if err := r.Store.ClearSQLParts(run.ID); err != nil {
					log.Printf("SQL checkpoints #%d: %v", run.ID, err)
				}
			}()
		}
		r.execBackup(ctx, task, run, job, pack, attempt)
	}()
}

// Keep the catalog in "running" until readback completes. A one-copy pass
// remains scoped to that location. SQL native file cleanup requires all.
func (r *Runner) verifyBeforePublish(ctx context.Context, task *Task, run *store.Run, mode string, expected int, lg *tasklog.Logger) error {
	pending := *run
	pending.Status, pending.VerifyStatus, pending.FinishedAt = store.StatusRunning, "running", nil
	if err := r.Store.UpdateRun(&pending); err != nil {
		return err
	}
	var location int64
	if mode == store.VerifyOne {
		location = r.cheapestCopy(run.ID)
	}
	passed := r.verifyRun(ctx, task, run.ID, location, lg)
	fresh, err := r.Store.GetRun(run.ID)
	if err != nil {
		return err
	}
	count := 0
	for _, loc := range fresh.Locations {
		if loc.Status == store.LocOK && loc.StorageID != nil {
			count++
		}
	}
	run.VerifyStatus, run.VerifiedAt, run.VerifyMsg = fresh.VerifyStatus, fresh.VerifiedAt, fresh.VerifyMsg
	if !passed || count != expected || ctx.Err() != nil || fresh.VerifyStatus != "ok" && !(mode == store.VerifyOne && fresh.VerifyStatus == "partial") {
		run.Status = store.StatusPartial
		if run.VerifyStatus != "failed" {
			run.VerifyStatus, run.VerifyMsg = "failed", "لم يكتمل التحقق من الوجهات المسجلة"
		}
		run.Error = strings.TrimSpace(run.Error + " فشل التحقق من النسخة. حُفظت النسخ السابقة.")
		lg.Printf("Verification prevented cleanup: %s", run.VerifyMsg)
	}
	return nil
}

func sameSQLSelection(entries []store.DBEntry, names []string) bool {
	if len(entries) != len(names) {
		return false
	}
	seen := map[string]bool{}
	for _, db := range entries {
		seen[db.Name] = true
	}
	for _, name := range names {
		if !seen[name] {
			return false
		}
		delete(seen, name)
	}
	return len(seen) == 0
}
