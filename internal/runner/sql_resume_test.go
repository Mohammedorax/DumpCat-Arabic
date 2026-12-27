package runner

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"dumpcat/internal/store"
)

func TestRecoverySQLJournal(t *testing.T) {
	for _, mode := range []string{"seal", "changed-ready", "canceled-ready", "changed-empty", "canceled", "changed", "stale-claim", "exhausted", "busy", "draining", "already-live"} {
		t.Run(mode, func(t *testing.T) {
			r, disk := recoveryRig(t)
			st := r.Store
			must := func(e error) {
				t.Helper()
				if e != nil {
					t.Fatal(e)
				}
			}
			src := &store.Server{Name: "sql", Engine: store.EngineMSSQL, Host: "127.0.0.1", Port: 1433}
			must(st.CreateServer(src))
			job := &store.Job{UUID: NewUUID(), Name: "checkpoint", ServerID: src.ID, Method: store.MethodMSSQL, Enabled: true, DBMode: "all", Threads: 1, Targets: []store.JobTarget{{StorageID: disk.ID}}, Options: store.JobOptions{SQLBundle: "zip", SQLCleanup: true}}
			must(st.CreateJob(job))
			job, e := st.GetJob(job.ID)
			must(e)
			plan, e := r.sqlPlan(job)
			must(e)
			run := &store.Run{UUID: NewUUID(), JobID: &job.ID, ServerID: &src.ID, JobUUID: job.UUID, Method: job.Method, Status: store.StatusRunning, Type: store.TypeFull}
			must(st.CreatePlannedRun(run, plan))
			ctx := context.Background()
			must(st.SaveSQLPart(ctx, run.ID, "db", "checkpoint"))
			prior := filepath.Join(disk.Config["path"], "prior.bak")
			must(os.WriteFile(prior, []byte("backup"), 0600))
			must(st.AddLocation(&store.RunLocation{RunID: run.ID, StorageID: &disk.ID, Path: "prior.bak", Status: store.LocUploading}))
			if mode == "changed-ready" || mode == "changed-empty" || mode == "canceled-ready" {
				other := &store.Storage{Name: "complete", Type: "local", Config: map[string]string{"path": t.TempDir()}}
				must(st.CreateStorage(other))
				if mode != "changed-empty" {
					run.Files = []store.BackupFile{{Name: "backup.zip", Size: 6}}
					run.SizeBytes = 6
					run.Databases = []store.DBEntry{{Name: "example"}}
					run.Meta = map[string]any{"server_host": "local"}
					must(st.UpdateRun(run))
				}
				must(st.AddLocation(&store.RunLocation{RunID: run.ID, StorageID: &other.ID, Path: "complete", Status: store.LocOK}))
				if mode == "canceled-ready" {
					must(st.DisarmSQLRestart(ctx, run.ID))
				}
				st.MarkInterrupted()
				job.Options.SQLCleanup = false
				must(st.UpdateJob(job))
				r.recoverSQLBackups()
				got, err := st.GetRun(run.ID)
				must(err)
				want := store.StatusPartial
				if mode == "changed-empty" {
					want = store.StatusFailed
				}
				if got.Status != want || got.VerifyStatus == "ok" || got.FinishedAt == nil || got.Error == "" {
					t.Fatalf("unexpected interrupted run: status=%s verification=%s error=%q", got.Status, got.VerifyStatus, got.Error)
				}
				if want == store.StatusPartial && (len(got.Files) != 1 || got.Files[0].Name != "backup.zip" || got.SizeBytes != 6 || len(got.Databases) != 1 || got.Meta["server_host"] != "local" || hasOKLocation(got, other.ID) == nil) {
					t.Fatal("completed destination lost its recovery data")
				}
				if b, err := os.ReadFile(prior); err != nil || string(b) != "backup" {
					t.Fatal("native backup removed during startup")
				}
				return
			}
			if mode == "canceled" {
				// Simulate a crash after the user gets a cancellation response
				// but before the worker writes its final status.
				r.ctx, r.tasks = ctx, map[string]*Task{}
				task, taskCtx := r.addTask("backup", run.ID, job.ID, job.Name)
				if !r.Cancel(task.Key) || taskCtx.Err() != context.Canceled {
					t.Fatal("backup cancellation not acknowledged")
				}
				if st.ClaimSQLRestart(store.SQLRestart{ID: run.ID, Plan: plan}) == nil {
					t.Fatal("canceled job still claimable with an old restart snapshot")
				}
			}
			st.MarkInterrupted()
			todo, e := st.InterruptedSQL()
			must(e)
			if mode == "canceled" {
				if len(todo) != 0 {
					t.Fatal("explicit cancellation replayed")
				}
				return
			}
			if len(todo) != 1 || todo[0].ID != run.ID || todo[0].Plan != plan {
				t.Fatal("interrupted job lost")
			}
			p := todo[0]
			if mode == "busy" || mode == "draining" || mode == "already-live" {
				r.jobRunning = map[int64]bool{job.ID: mode != "draining"}
				r.draining = mode == "draining"
				if mode == "already-live" {
					r.ctx, r.tasks = ctx, map[string]*Task{}
					task, _ := r.addTask("backup", run.ID, job.ID, job.Name)
					defer task.cancel()
				}
				r.recoverSQLBackups()
				got, err := st.GetRun(run.ID)
				must(err)
				if mode == "already-live" {
					if got.Status != store.StatusRunning || got.Error != "" {
						t.Fatal("recovery disturbed a live task")
					}
				} else if got.Status != store.StatusFailed || got.Error == "" {
					t.Fatal("interrupted run left active without a worker")
				}
			} else if mode == "changed" {
				job.Options.SQLCleanup = false
				must(st.UpdateJob(job))
				r.recoverSQLBackups()
				x, e := st.GetRun(run.ID)
				must(e)
				if x.Status != store.StatusFailed || x.Error == "" {
					t.Fatal("changed job allowed")
				}
			} else if mode == "exhausted" {
				p.Attempts = 3
				if r.resumeSQL(run, p) == nil {
					t.Fatal("unbounded recovery loop")
				}
			} else {
				must(st.ClaimSQLRestart(p))
				if st.ClaimSQLRestart(p) == nil {
					t.Fatal("stale claim accepted twice")
				}
				saved, e := st.SQLParts(run.ID)
				must(e)
				if saved["db"] != "checkpoint" {
					t.Fatal("lost checkpoint")
				}
				if mode == "seal" {
					run.Status, run.VerifyStatus = store.StatusSuccess, "ok"
					must(st.UpdateRun(run))
					loc := &store.RunLocation{RunID: run.ID, StorageID: &disk.ID, Path: "new", Status: store.LocOK}
					must(st.AddLocation(loc))
					if st.SealSQL(ctx, run.ID, 1) == nil {
						t.Fatal("unverified location allowed deletion")
					}
					must(st.RecordCopyCheck(loc.ID, ""))
					must(st.RefreshCopyChecks(run.ID))
					if st.SealSQL(ctx, run.ID, 2) == nil {
						t.Fatal("wrong destination count")
					}
					must(st.SealSQL(ctx, run.ID, 1))
					must(st.ClearSQLParts(run.ID))
					saved, e = st.SQLParts(run.ID)
					must(e)
					if len(saved) != 0 {
						t.Fatal("terminal checkpoint remained")
					}
				}
			}
			if b, e := os.ReadFile(prior); e != nil || string(b) != "backup" {
				t.Fatal("previous file removed")
			}
		})
	}
}
