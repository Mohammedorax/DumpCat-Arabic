package runner

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"dumpcat/internal/secret"
	"dumpcat/internal/storage"
	"dumpcat/internal/store"
	"dumpcat/internal/tasklog"
)

func TestRecoveryFloor(t *testing.T) {
	for _, mode := range []string{"dependent-elsewhere", "nested-copy", "missing-replacement", "legacy-failed", "failed", "partial", "unchecked", "verified", "canceled", "damaged-after-copy",
		"publish-failed", "publish-ok", "unregistered-target", "empty", "verify-one", "manual-one", "verify-all"} {
		t.Run(mode, func(t *testing.T) {
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			dir := t.TempDir()
			key, err := secret.Load(filepath.Join(dir, "key"), "")
			must(err)
			st, err := store.Open(filepath.Join(dir, "test.db"), key)
			must(err)
			defer st.Close()
			sm := storage.NewManager(st, filepath.Join(dir, "rclone"), func() string { return "" }, func() []string { return nil })
			r := &Runner{Store: st, Storage: sm}
			src := &store.Server{Name: "sql", Host: "localhost", Engine: store.EngineMSSQL}
			must(st.CreateServer(src))
			disk := &store.Storage{Name: "local", Type: "local", Config: map[string]string{"path": dir}}
			must(st.CreateStorage(disk))
			job := &store.Job{UUID: NewUUID(), Name: "recovery", ServerID: src.ID, Method: store.MethodMSSQL, DBMode: "all", Threads: 1,
				Targets: []store.JobTarget{{StorageID: disk.ID}}, Retention: store.Retention{KeepLast: 1}, Options: store.JobOptions{VerifyMode: store.VerifyAll}}
			must(st.CreateJob(job))
			add := func(label string, when int64) *store.Run {
				data := []byte("good")
				run := &store.Run{UUID: NewUUID(), JobID: &job.ID, JobUUID: job.UUID, ServerID: &src.ID, JobSlug: "test", DirName: label,
					Type: store.TypeFull, Method: store.MethodMSSQL, StartedAt: time.Unix(when, 0), Status: store.StatusSuccess, VerifyStatus: "ok",
					Files: []store.BackupFile{{Name: "data.bak", Size: 4, SHA256: fmt.Sprintf("%x", sha256.Sum256(data))}}}
				must(st.CreateRun(run))
				l := &store.RunLocation{RunID: run.ID, StorageID: &disk.ID, StorageName: "local", StorageType: "local", Path: run.RelDir(), Status: store.LocOK}
				must(st.AddLocation(l))
				if label != "next" && mode != "legacy-failed" || mode == "nested-copy" || mode == "dependent-elsewhere" || mode == "missing-replacement" || mode == "verified" || mode == "partial" || mode == "canceled" {
					must(st.RecordCopyCheck(l.ID, ""))
				}
				d := filepath.Join(dir, run.RelDir())
				must(os.MkdirAll(d, 0700))
				must(os.WriteFile(filepath.Join(d, "data.bak"), data, 0600))
				writeTestManifest(t, d, run)
				return run
			}
			old := add("prior", 1000)
			diff := add("prior-diff", 1001)
			diff.Type, diff.BaseID, diff.ParentID = store.TypeDifferential, &old.ID, &old.ID
			must(st.UpdateRun(diff))
			latest := add("next", 2000)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch mode {
			case "publish-failed", "publish-ok", "unregistered-target", "empty":
				latest.VerifyStatus = ""
				latest.Meta = map[string]any{"server_host": "qa"}
				expected := 1
				switch mode {
				case "publish-failed":
					must(os.WriteFile(filepath.Join(dir, latest.RelDir(), "data.bak"), []byte("evil"), 0600))
				case "unregistered-target":
					expected++
				case "empty":
					latest.Files = nil
				}
				must(r.verifyBeforePublish(ctx, &Task{}, latest, store.VerifyAll, expected, tasklog.Discard()))
				pending, e := st.GetRun(latest.ID)
				must(e)
				if pending.Status != store.StatusRunning || pending.FinishedAt != nil {
					t.Fatal("success published before final commit")
				}
				if mode == "publish-ok" {
					if latest.Status != store.StatusSuccess || latest.VerifyStatus != "ok" || latest.Meta["server_host"] != "qa" {
						t.Fatal("verified backup not ready")
					}
				} else if latest.Status != store.StatusPartial || latest.VerifyStatus != "failed" || latest.Error == "" {
					t.Fatal("failed check was not reported")
				}
			case "verify-one", "manual-one", "verify-all":
				second := t.TempDir()
				other := &store.Storage{Name: "second", Type: "local", Config: map[string]string{"path": second}}
				must(st.CreateStorage(other))
				job.Targets = append(job.Targets, store.JobTarget{StorageID: other.ID})
				for _, run := range []*store.Run{old, diff, latest} {
					must(st.AddLocation(&store.RunLocation{RunID: run.ID, StorageID: &other.ID, StorageName: other.Name, StorageType: "local", Path: run.RelDir(), Status: store.LocOK}))
					path := filepath.Join(second, run.RelDir())
					must(os.MkdirAll(path, 0700))
					must(os.WriteFile(filepath.Join(path, "data.bak"), []byte("good"), 0600))
					writeTestManifest(t, path, run)
				}
				if !r.verifyRun(ctx, &Task{}, old.ID, 0, tasklog.Discard()) {
					t.Fatal("previous full could not be verified")
				}
				one := r.cheapestCopy(latest.ID)
				if one == 0 {
					t.Fatal("no preferred location")
				}
				if mode == "manual-one" {
					if !r.verifyRun(ctx, &Task{}, latest.ID, one, tasklog.Discard()) {
						t.Fatal("manual verification failed")
					}
				} else {
					check := store.VerifyOne
					if mode == "verify-all" {
						check = store.VerifyAll
					}
					must(r.verifyBeforePublish(ctx, &Task{}, latest, check, 2, tasklog.Discard()))
					must(st.UpdateRun(latest))
				}
				fresh, e := st.GetRun(latest.ID)
				must(e)
				expectedStatus := "partial"
				if mode == "verify-all" {
					expectedStatus = "ok"
				}
				if len(fresh.Locations) != 2 || fresh.VerifyStatus != expectedStatus {
					t.Fatal("invalid catalog state")
				}
				r.applyRetention(ctx, job, tasklog.Discard())
				for _, loc := range fresh.Locations {
					root := dir
					if *loc.StorageID == other.ID {
						root = second
					}
					for _, run := range []*store.Run{old, diff} {
						b, e := os.ReadFile(filepath.Join(root, run.RelDir(), "data.bak"))
						if mode == "verify-all" || loc.ID == one {
							if !os.IsNotExist(e) {
								t.Errorf("verified replacement did not allow cleanup on %s", loc.StorageName)
							}
						} else if e != nil || string(b) != "good" {
							t.Errorf("verification on one storage erased %s on another", run.DirName)
						}
					}
				}
				return
			case "dependent-elsewhere":
				other := &store.Storage{Name: "other", Type: "local", Config: map[string]string{"path": t.TempDir()}}
				must(st.CreateStorage(other))
				must(st.AddLocation(&store.RunLocation{RunID: diff.ID, StorageID: &other.ID, StorageName: other.Name, StorageType: "local", Path: diff.RelDir(), Status: store.LocOK}))
				dest := filepath.Join(other.Config["path"], diff.RelDir())
				must(os.MkdirAll(dest, 0700))
				must(os.WriteFile(filepath.Join(dest, "data.bak"), []byte("good"), 0600))
				writeTestManifest(t, dest, diff)
				active, e := st.GetRun(diff.ID)
				must(e)
				must(r.DeleteRun(ctx, diff.ID, hasOKLocation(active, disk.ID).ID, false))
				r.applyRetention(ctx, job, tasklog.Discard())
				if _, e := os.Stat(filepath.Join(dir, old.RelDir(), "data.bak")); e != nil {
					t.Fatal("a retained child lost its only parent", e)
				}
				return
			case "nested-copy":
				nested := filepath.Join(dir, diff.RelDir(), "other", "job")
				must(os.MkdirAll(nested, 0700))
				must(os.WriteFile(filepath.Join(nested, "copy.bak"), []byte("keep"), 0600))
				r.applyRetention(ctx, job, tasklog.Discard())
				for _, filename := range []string{filepath.Join(nested, "copy.bak"), filepath.Join(dir, old.RelDir(), "data.bak"), filepath.Join(dir, diff.RelDir(), "data.bak")} {
					_, err := os.Stat(filename)
					must(err)
				}
				return
			case "missing-replacement":
				must(os.Remove(filepath.Join(dir, latest.RelDir(), "data.bak")))
			case "failed", "legacy-failed":
				latest.VerifyStatus = "failed"
			case "unchecked":
				latest.VerifyStatus = ""
			case "partial":
				latest.Status = store.StatusPartial
			case "canceled":
				cancel()
			case "damaged-after-copy":
				must(os.WriteFile(filepath.Join(dir, latest.RelDir(), "data.bak"), []byte("evil"), 0600))
				if r.verifyRun(ctx, &Task{}, latest.ID, 0, tasklog.Discard()) {
					t.Fatal("same-size corruption passed")
				}
				latest, err = st.GetRun(latest.ID)
				must(err)
			}
			must(st.UpdateRun(latest))
			if latest.VerifyStatus == "failed" {
				current, e := st.GetRun(latest.ID)
				must(e)
				if r.chainIntact(current) {
					t.Fatal("a failed backup is still eligible as a differential base")
				}
			}
			if mode == "verified" {
				// Disable an otherwise eligible cleanup, then enable it only by override.
				before, e := st.RetentionCandidates(job.ID)
				must(e)
				job.Targets[0].Retention = &store.Retention{}
				r.applyRetention(ctx, job, tasklog.Discard())
				after, e := st.RetentionCandidates(job.ID)
				must(e)
				if !reflect.DeepEqual(before, after) {
					t.Fatal("disabled retention changed catalog")
				}
				for _, run := range []*store.Run{old, diff, latest} {
					data, e := os.ReadFile(filepath.Join(dir, run.RelDir(), "data.bak"))
					if e != nil || string(data) != "good" {
						t.Fatalf("disabled retention changed %s: %v", run.DirName, e)
					}
				}
				job.Targets[0].Retention = &store.Retention{KeepLast: 1}
				job.Retention = store.Retention{}
			}
			r.applyRetention(ctx, job, tasklog.Discard())
			for _, run := range []*store.Run{old, diff} {
				path := filepath.Join(dir, run.RelDir(), "data.bak")
				data, e := os.ReadFile(path)
				if mode == "verified" || mode == "publish-ok" {
					if !os.IsNotExist(e) {
						t.Errorf("eligible chain was not pruned: %s", run.DirName)
					}
				} else if e != nil || string(data) != "good" {
					t.Errorf("lost %s under %s: %v", run.DirName, mode, e)
				}
			}
		})
	}
}
