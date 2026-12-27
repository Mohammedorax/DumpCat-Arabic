package runner

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"dumpcat/internal/engine"
	"dumpcat/internal/folderpack"
	"dumpcat/internal/mssql"
	"dumpcat/internal/secret"
	"dumpcat/internal/storage"
	"dumpcat/internal/store"
	"dumpcat/internal/tasklog"
)

// Runs only on the isolated Windows release VM. The fixture has its own
// random name and is dropped only after a successful CREATE.
func TestSQLBundleIntegration(t *testing.T) {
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
	src.BackupDir = filepath.Join(src.BackupDir, "bundle-"+NewUUID())
	must(os.Mkdir(src.BackupDir, 0700))
	must(st.CreateServer(src))
	disk := &store.Storage{Name: "local", Type: "local", Config: map[string]string{"path": filepath.Join(dir, "backups")}}
	must(st.CreateStorage(disk))
	pool, err := mssql.Open(ctx, src, "")
	must(err)
	defer pool.Close()
	names := []string{"qa_a_" + strings.ReplaceAll(NewUUID(), "-", ""), "qa_b_" + strings.ReplaceAll(NewUUID(), "-", "")}
	exec := func(q string) { t.Helper(); _, e := pool.ExecContext(ctx, q); must(e) }
	for _, name := range names {
		quoted := mssql.QuoteName(name)
		exec("CREATE DATABASE " + quoted)
		defer func() {
			_, e := pool.ExecContext(ctx, "DROP DATABASE "+quoted)
			if e != nil {
				t.Error(e)
			}
		}()
		exec("CREATE TABLE " + quoted + ".dbo.items (id INT PRIMARY KEY, title NVARCHAR(64), payload VARBINARY(20), qty DECIMAL(10,2)); INSERT INTO " + quoted + ".dbo.items VALUES (1,N'عربي',0x00FF,42.37),(2,NULL,0x01,-1.25),(3,N'',NULL,NULL)")
	}
	// A foreign file in the SQL staging folder must never enter the archive or be deleted.
	sentinel := filepath.Join(src.BackupDir, "unrelated-"+NewUUID()+".bak")
	must(os.WriteFile(sentinel, []byte("untouched"), 0600))
	defer os.Remove(sentinel)
	before, err := filepath.Glob(filepath.Join(src.BackupDir, "*.bak"))
	must(err)
	r := New(st, sm, tools, nil, dir, "qa")
	defer r.Shutdown(time.Minute)
	job := &store.Job{UUID: NewUUID(), Name: "sql bundle", ServerID: src.ID, Method: store.MethodMSSQL, DBMode: "all",
		Compression: "zstd", CompressionLevel: 1, Encrypt: true, Passphrase: NewUUID(), Threads: 2, Enabled: true,
		Options: store.JobOptions{SQLBundle: "zip", SQLCleanup: true, CompareContent: true, VerifyOnly: true, VerifyMode: store.VerifyAll},
		Targets: []store.JobTarget{{StorageID: disk.ID}}}
	must(st.CreateJob(job))
	backup := func(typ string) *store.Run {
		t.Helper()
		v, e := r.StartBackup(job.ID, typ, "manual", "qa")
		must(e)
		waitFor(t, func() bool { return !r.IsJobRunning(job.ID) })
		v, e = st.GetRun(v.ID)
		must(e)
		if v.Type != typ || v.Status != store.StatusSuccess || v.VerifyStatus != "ok" || len(v.Files) != 1 || v.Files[0].Kind != bundleKind || len(v.Databases) < 2 {
			t.Fatalf("bundle %s: %s %s %s\n%s", typ, v.Status, v.Error, v.VerifyMsg, readLog(r.RunLogPath(v.ID)))
		}
		if v.Meta[bundleManifestDigest] == nil || !r.verifyRun(ctx, &Task{}, v.ID, 0, tasklog.Discard()) {
			t.Fatal("stored archive and manifest failed independent verification")
		}
		if !strings.Contains(readLog(r.RunLogPath(v.ID)), "RESTORE VERIFYONLY") {
			t.Fatal("missing native integrity check")
		}
		after, e := filepath.Glob(filepath.Join(src.BackupDir, "*.bak"))
		must(e)
		if len(after) != len(before) {
			t.Fatalf("expected only unrelated BAKs: %v", after)
		}
		if b, e := os.ReadFile(sentinel); e != nil || string(b) != "untouched" {
			t.Fatal("foreign BAK changed")
		}
		t.Logf("PASS SQL %s: %d databases, one %s, verified readback, native cleanup and unrelated BAK preserved", typ, len(v.Databases), v.Files[0].Name)
		return v
	}
	full := backup(store.TypeFull)
	if !strings.HasSuffix(full.Files[0].Name, ".zip.age") {
		t.Fatal("expected encrypted ZIP")
	}
	for _, name := range names {
		exec("INSERT INTO " + mssql.QuoteName(name) + ".dbo.items VALUES (4,N'تفاضلي',0xFD,12.70)")
	}
	job.Options.SQLBundle = "7z"
	job.Encrypt = false
	job.Passphrase = ""
	must(st.UpdateJob(job))
	diff := backup(store.TypeDifferential)
	if !strings.HasSuffix(diff.Files[0].Name, ".7z") || diff.ParentID == nil || *diff.ParentID != full.ID {
		t.Fatal("differential chain not recorded")
	}
	for _, name := range names {
		exec("UPDATE " + mssql.QuoteName(name) + ".dbo.items SET title=N'تعديل' WHERE id=1")
	}
	drill := func(run *store.Run, dbs []string, rows int) {
		t.Helper()
		d := &store.Drill{Name: "verified restore " + run.Type, JobID: job.ID, TargetServerID: src.ID, Schedule: "0 2 * * 0", Enabled: true, Databases: dbs}
		for _, name := range dbs {
			query := fmt.Sprintf("SELECT COUNT(*) FROM dbo.items HAVING COUNT(*)=%d AND SUM(CASE WHEN (id=1 AND title=N'عربي' AND payload=0x00FF AND qty=42.37) OR (id=2 AND title IS NULL AND payload=0x01 AND qty=-1.25) OR (id=3 AND title=N'' AND payload IS NULL AND qty IS NULL) OR (id=4 AND title=N'تفاضلي' AND qty=12.70) THEN 1 ELSE 0 END)=%d", rows, rows)
			d.Assertions = append(d.Assertions, store.DrillAssertion{Database: name, Name: "check " + name, SQL: query})
		}
		must(st.CreateDrill(d))
		x, e := r.StartDrill(d.ID, run.ID, "manual", "qa")
		must(e)
		waitFor(t, func() bool { y, e := st.GetDrillRun(x.ID); must(e); return y.Status != store.StatusRunning })
		x, e = st.GetDrillRun(x.ID)
		must(e)
		if x.Status != store.DrillPassed || len(x.Leftover) > 0 || len(x.Databases) != len(dbs) {
			t.Fatalf("drill %s: %s %s\n%s", run.Type, x.Status, x.Error, readLog(r.DrillLogPath(x.ID)))
		}
		for _, k := range []string{"integrity", "content", "sql", "rows"} {
			if !hasCheck(x, k, store.CheckOK) {
				t.Fatalf("missing %s check", k)
			}
		}
		for _, d := range x.Databases {
			var n int
			must(pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM sys.databases WHERE name=@p1", d.Temp).Scan(&n))
			if n != 0 {
				t.Fatal("temporary database left behind")
			}
		}
		t.Logf("PASS SQL %s restore: %d separate copies, Arabic, binary, NULL, decimal, content and DBCC CHECKDB", run.Type, len(dbs))
	}
	drill(full, names[:1], 3)
	drill(diff, names, 4)
	for _, n := range names {
		var count int
		must(pool.QueryRowContext(ctx, "SELECT COUNT(*) FROM "+mssql.QuoteName(n)+".dbo.items WHERE id=1 AND title=N'تعديل'").Scan(&count))
		if count != 1 {
			t.Fatal("source changed by restore")
		}
	}
	// Exercise the real SQL driver, real ZIP/7z and normal job completion.
	// Fail differentials before the next full backup changes SQL's base.
	failure := func(typ, format, phase string) {
		t.Helper()
		job.Options.SQLBundle = format
		must(st.UpdateJob(job))
		prior, e := snapshotNativeBAKs(src.BackupDir)
		must(e)
		var captured map[string]string
		var injected bool
		var newBAKs []string
		pack := func(c context.Context, stage, dest string, files map[string]folderpack.BAK, level, threads int) error {
			initial, err := snapshotNativeBAKs(src.BackupDir)
			if err != nil {
				return err
			}
			captured = initial
			// Match the SQL files to the checksums recorded by the staging
			// sink. Duplicates count separately and earlier files must survive.
			counts := map[string]int{}
			for _, f := range files {
				counts[f.SHA256]++
			}
			for p, sum := range prior {
				if initial[p] != sum {
					return fmt.Errorf("pre-existing BAK changed: %s", p)
				}
			}
			for p, sum := range initial {
				if _, old := prior[p]; old {
					continue
				}
				if counts[sum] < 1 {
					return fmt.Errorf("unmatched BAK: %s", p)
				}
				counts[sum]--
				newBAKs = append(newBAKs, p)
			}
			if len(newBAKs) != len(files) || len(files) != len(full.Databases) {
				return fmt.Errorf("expected %d databases, found %d staged and %d native", len(full.Databases), len(files), len(newBAKs))
			}
			if phase == "compression" {
				// The actual packer cannot publish to an occupied destination.
				if err = os.Mkdir(dest, 0700); err != nil {
					return err
				}
				err = folderpack.PackBAKs(c, stage, dest, files, level, threads)
				injected = err != nil
				return err
			}
			if err = folderpack.PackBAKs(c, stage, dest, files, level, threads); err != nil {
				return err
			}
			// First prove it is valid, then damage only the disposable output.
			if err = folderpack.CheckBAKs(c, dest, files, ""); err != nil {
				return err
			}
			if err = os.Truncate(dest, 8); err != nil {
				return err
			}
			injected = true
			return nil
		}
		attempt, e := r.startBackup(job.ID, typ, "manual", "qa", pack)
		must(e)
		waitFor(t, func() bool { return !r.IsJobRunning(job.ID) })
		attempt, e = st.GetRun(attempt.ID)
		must(e)
		want := "فشل ضغط ملفات BAK"
		if phase == "verification" {
			want = "فشل التحقق من الأرشيف بعد الضغط"
		}
		if !injected || attempt.Type != typ || attempt.Status != store.StatusFailed || attempt.VerifyStatus == "ok" ||
			!strings.Contains(attempt.Error, want) || len(attempt.Files) != 0 || len(attempt.Databases) != len(newBAKs) {
			t.Fatalf("expected %s failure for %s/%s: %s %s\n%s", phase, typ, format, attempt.Status, attempt.Error, readLog(r.RunLogPath(attempt.ID)))
		}
		for _, loc := range attempt.Locations {
			if loc.Status == store.LocOK {
				t.Fatal("published failed archive")
			}
		}
		after, e := snapshotNativeBAKs(src.BackupDir)
		must(e)
		if !maps.Equal(captured, after) {
			t.Fatal("BAK set or SHA-256 changed after failure")
		}
		for _, p := range newBAKs {
			exec("RESTORE VERIFYONLY FROM DISK = " + mssql.QuoteString(p) + " WITH CHECKSUM")
		}
		t.Logf("PASS SQL %s %s %s failure: %d original BAK files retained, SHA-256 unchanged, RESTORE VERIFYONLY WITH CHECKSUM passed", typ, format, phase, len(newBAKs))
	}
	for _, phase := range []string{"compression", "verification"} {
		failure(store.TypeDifferential, "7z", phase)
	}
	for _, phase := range []string{"compression", "verification"} {
		failure(store.TypeFull, "zip", phase)
	}
	before, err = filepath.Glob(filepath.Join(src.BackupDir, "*.bak"))
	must(err)
	// A second local target blocked by a regular file makes the job partial.
	// Even after one successful copy, all original BAK files must survive.
	blocked := filepath.Join(dir, "not-a-directory")
	must(os.WriteFile(blocked, []byte("target"), 0600))
	other := &store.Storage{Name: "blocked", Type: "local", Config: map[string]string{"path": blocked}}
	must(st.CreateStorage(other))
	job.Targets = append(job.Targets, store.JobTarget{StorageID: other.ID})
	job.Options.SQLBundle = "zip"
	must(st.UpdateJob(job))
	partial, e := r.StartBackup(job.ID, store.TypeFull, "manual", "qa")
	must(e)
	waitFor(t, func() bool { return !r.IsJobRunning(job.ID) })
	partial, e = st.GetRun(partial.ID)
	must(e)
	after, e := filepath.Glob(filepath.Join(src.BackupDir, "*.bak"))
	must(e)
	if partial.Status != store.StatusPartial || len(after) != len(before)+len(partial.Databases) || len(partial.Databases) < 2 {
		t.Fatalf("unsafe partial: %s native=%d expected=%d\n%s", partial.Status, len(after), len(before)+len(partial.Databases), readLog(r.RunLogPath(partial.ID)))
	}
	t.Log("PASS failed secondary storage retained all original BAKs, live databases preserved")
}

// Snapshot only this test's isolated SQL Server directory. Stream each BAK
// so even a large fixture will not be loaded into memory.
func snapshotNativeBAKs(dir string) (map[string]string, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.bak"))
	if err != nil {
		return nil, err
	}
	result := map[string]string{}
	for _, p := range paths {
		f, e := os.Open(p)
		if e != nil {
			return nil, e
		}
		h := sha256.New()
		_, e = io.Copy(h, f)
		if closeErr := f.Close(); e == nil {
			e = closeErr
		}
		if e != nil {
			return nil, e
		}
		result[p] = fmt.Sprintf("%x", h.Sum(nil))
	}
	return result, nil
}
