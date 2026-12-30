package runner

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"dumpcat/internal/notify"
	"dumpcat/internal/store"
)

func BenchmarkPostBackupNotice(b *testing.B) {
	for _, n := range []int{1, 1000, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			st, err := store.Open(filepath.Join(b.TempDir(), "fixture.db"), nil)
			if err != nil {
				b.Fatal(err)
			}
			defer st.Close()
			r := Runner{Store: st, Notifier: &notify.Notifier{Store: st}}
			job := &store.Job{ID: 1, NotifyFailure: true}
			run := &store.Run{UUID: "test", Status: store.StatusSuccess, Method: store.MethodMSSQL, Type: store.TypeFull}
			for i := 0; i < n; i++ {
				name := fmt.Sprintf("db%05d", i)
				run.Databases = append(run.Databases, store.DBEntry{Name: name, File: name + ".bak"})
				run.Files = append(run.Files, store.BackupFile{Name: name + ".bak", Database: name, Size: 4096, SHA256: fmt.Sprintf("%064x", i)})
			}
			if err := st.CreateRun(run); err != nil {
				b.Fatal(err)
			}
			if err := st.AddLocation(&store.RunLocation{RunID: run.ID, StorageName: "local", Path: "backup", Status: store.LocOK}); err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				r.notifyRun(run, job, time.Minute)
			}
		})
	}
}
