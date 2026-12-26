package runner

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dumpcat/internal/engine"
	"dumpcat/internal/mssql"
	"dumpcat/internal/secret"
	"dumpcat/internal/storage"
	"dumpcat/internal/store"
)

// Runs only on the isolated Windows release VM. The fixture has its own
// random name and is dropped only after a successful CREATE.
func TestSQLServerRestoreDrillIntegration(t *testing.T) {
	if os.Getenv("DUMPCAT_QA_SQL") != "yes" {
		t.Skip("requires disposable SQL Server VM")
	}
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		t.Fatal("requires hosted Windows VM")
	}
	port, err := strconv.Atoi(os.Getenv("DUMPCAT_QA_PORT"))
	if err != nil || port < 1 || port > 65535 {
		t.Fatal("invalid fixture port")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	dir := t.TempDir()
	box, err := secret.Load(filepath.Join(dir, "master.key"), "")
	must(err)
	st, err := store.Open(filepath.Join(dir, "dumpcat.db"), box)
	must(err)
	defer st.Close()
	tools := engine.NewTools(func() map[string]string { return nil })
	sm := storage.NewManager(st, filepath.Join(dir, "rclone"), func() string { return "" }, func() []string { return nil })
	src := &store.Server{Engine: store.EngineMSSQL, Name: "SQL QA", Host: "127.0.0.1", Port: port, Username: "@windows", TLSMode: "required", Flavor: "auto", BackupDir: `C:\DumpCatScheduleQA\native`}
	must(st.CreateServer(src))
	disk := &store.Storage{Name: "local", Type: "local", Config: map[string]string{"path": filepath.Join(dir, "backups")}}
	must(st.CreateStorage(disk))
	pool, err := mssql.Open(ctx, src, "")
	must(err)
	defer pool.Close()
	name := "dcqa_" + strings.ReplaceAll(NewUUID(), "-", "")
	quoted := mssql.QuoteName(name)
	_, err = pool.ExecContext(ctx, "CREATE DATABASE "+quoted)
	must(err)
	defer func() {
		if _, err := pool.ExecContext(ctx, "DROP DATABASE "+quoted); err != nil {
			t.Error(err)
		}
	}()
	fixture := quoted + ".dbo.items"
	_, err = pool.ExecContext(ctx, "CREATE TABLE "+fixture+" (id INT PRIMARY KEY, title NVARCHAR(64), payload VARBINARY(20), qty DECIMAL(10,2)); INSERT INTO "+fixture+" VALUES (1,N'عربي',0x00FF,42.37),(2,NULL,0x01,-1.25),(3,N'',NULL,NULL)")
	must(err)
	r := New(st, sm, tools, nil, dir, "qa")
	defer r.Shutdown(time.Minute)
	job := &store.Job{UUID: NewUUID(), Name: "drill fixture", ServerID: src.ID, Method: store.MethodMSSQL, DBMode: "include", Databases: []string{name}, Compression: "zstd", Threads: 1, Enabled: true,
		Options: store.JobOptions{CompareContent: true, VerifyOnly: true, VerifyMode: store.VerifyAll, NativeCompression: "off"}, Targets: []store.JobTarget{{StorageID: disk.ID}}}
	must(st.CreateJob(job))
	run, err := r.StartBackup(job.ID, store.TypeFull, "manual", "qa")
	must(err)
	waitFor(t, func() bool {
		x, e := st.GetRun(run.ID)
		must(e)
		return x.Status != store.StatusQueued && x.Status != store.StatusRunning && (x.Status != store.StatusSuccess || x.VerifyStatus == "ok" || x.VerifyStatus == "failed")
	})
	run, err = st.GetRun(run.ID)
	must(err)
	if run.Status != store.StatusSuccess || run.VerifyStatus != "ok" {
		t.Fatalf("backup: %v %s", run.Error, readLog(r.RunLogPath(run.ID)))
	}
	t.Log("PASS SQL Server native backup with verification")
	// Keep the row count unchanged but modify the source. The restored copy
	// must have the original values and the source must retain this change.
	_, err = pool.ExecContext(ctx, "UPDATE "+fixture+" SET title=N'تعديل' WHERE id=1")
	must(err)
	mismatch := mssql.CheckContent(ctx, src, run, store.DrillDB{Name: name, Temp: name})
	if mismatch == nil || mismatch.Status != store.CheckFailed {
		t.Fatalf("did not detect value change: %+v", mismatch)
	}
	d := &store.Drill{Name: "SQL Restore", JobID: job.ID, TargetServerID: src.ID, Schedule: "0 2 * * 0", Enabled: true, Databases: []string{name},
		Assertions: []store.DrillAssertion{{Database: name, Name: "exact values", SQL: "SELECT COUNT(*) FROM dbo.items HAVING COUNT(*)=3 AND SUM(CASE WHEN (id=1 AND title=N'عربي' AND payload=0x00FF AND qty=42.37) OR (id=2 AND title IS NULL AND payload=0x01 AND qty=-1.25) OR (id=3 AND title=N'' AND payload IS NULL AND qty IS NULL) THEN 1 ELSE 0 END)=3"}}}
	must(st.CreateDrill(d))
	x, err := r.StartDrill(d.ID, 0, "manual", "qa")
	must(err)
	waitFor(t, func() bool { y, e := st.GetDrillRun(x.ID); must(e); return y.Status != store.StatusRunning })
	x, err = st.GetDrillRun(x.ID)
	must(err)
	if x.Status != store.DrillPassed || len(x.Leftover) > 0 || len(x.Databases) != 1 || x.Databases[0].Rows != 3 {
		t.Fatalf("restore: %+v\n%s", x, readLog(r.DrillLogPath(x.ID)))
	}
	for _, kind := range []string{"restore", "tables", "rows", "content", "integrity", "sql"} {
		if !hasCheck(x, kind, store.CheckOK) {
			t.Fatalf("missing %s: %+v", kind, x.Checks)
		}
	}
	var n int
	must(pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+fixture+" WHERE id=1 AND title=N'تعديل'").Scan(&n))
	if n != 1 {
		t.Fatal("live source was changed")
	}
	must(pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM sys.databases WHERE name=@p1", x.Databases[0].Temp).Scan(&n))
	if n != 0 {
		t.Fatal("temporary copy not cleaned up")
	}
	t.Log("PASS real SQL Server restore, DBCC CHECKDB, Arabic/binary/NULL/decimal comparison, changed source preserved, scratch database removed")
}
