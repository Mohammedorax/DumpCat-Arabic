package runner

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"dumpcat/internal/store"
)

func TestRecoverySQLJournal(t *testing.T) {
	for _, mode := range []string{"seal", "canceled", "changed", "stale-claim", "exhausted"} {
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
			if mode == "canceled" {
				st.SetRunStatus(run.ID, store.StatusCanceled, "manual")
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
			if mode == "changed" {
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
