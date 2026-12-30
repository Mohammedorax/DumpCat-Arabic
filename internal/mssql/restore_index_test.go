package mssql

import (
	"fmt"
	"strings"
	"testing"

	"dumpcat/internal/engine"
	"dumpcat/internal/store"
)

type planSource struct {
	engine.RestoreSource
	run *store.Run
}

func (s planSource) Files() map[string]store.BackupFile {
	m := map[string]store.BackupFile{}
	for _, f := range s.run.Files {
		m[f.Name] = f
	}
	return m
}

func BenchmarkRestoreDatabasePlan(b *testing.B) {

	for _, size := range []int{1, 200, 750} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			run := &store.Run{ID: 1, Type: store.TypeFull}
			headers := map[string]any{}
			for i := 0; i < size; i++ {
				name := fmt.Sprintf("fixture_%d", i)
				run.Databases = append(run.Databases, store.DBEntry{Name: name, File: name + ".bak"})
				run.Files = append(run.Files, store.BackupFile{Name: name + ".bak"})
				headers[name] = headerMeta(&Header{Database: name, Type: "full", FirstLSN: "10", LastLSN: "20", RecoveryModel: "FULL", BackupSetGUID: name})
			}
			run.Meta = map[string]any{"mssql": headers}
			chain := []engine.ChainRun{{Run: run, Source: planSource{run: run}}}
			spec := &engine.RestoreSpec{Run: run, Databases: run.Databases}
			for b.Loop() {
				parts := indexRestoreChain(chain)
				for _, e := range run.Databases {
					p, err := planDatabaseFiles(&instance{}, parts, nil, e, spec)
					if err != nil || p.files[0].hdr.BackupSetGUID != e.Name || p.files[0].file.Name != e.File {
						b.Fatalf("%s %v", e.Name, err)
					}
				}
			}
		})
	}
}

func TestRestoreIndex(t *testing.T) {

	full := &store.Run{ID: 1, Type: store.TypeFull, Databases: []store.DBEntry{{Name: "orders", File: "first.bak"}, {Name: "orders", File: "last.bak.zst"}}, Files: []store.BackupFile{{Name: "last.bak"}}, Meta: map[string]any{"mssql": map[string]any{"orders": headerMeta(&Header{BackupSetGUID: "full-guid"})}}}
	diff := &store.Run{ID: 2, Type: store.TypeDifferential, Databases: []store.DBEntry{{Name: "orders", File: "diff.bak"}}, Files: []store.BackupFile{{Name: "diff.bak"}}, Meta: map[string]any{"mssql": map[string]any{"orders": headerMeta(&Header{BackupSetGUID: "diff-guid"})}}}
	chain := []engine.ChainRun{{Run: full, Source: planSource{run: full}}, {Run: diff, Source: planSource{run: diff}}}
	spec := &engine.RestoreSpec{Run: diff, Target: &store.Server{Name: "target"}, Rename: map[string]string{"orders": "copy"}}
	plan := func() (*dbRestore, error) {
		return planDatabaseFiles(&instance{}, indexRestoreChain(chain), nil, store.DBEntry{Name: "orders"}, spec)
	}
	p, err := plan()
	if err != nil {
		t.Fatal(err)
	}
	if p.target != "copy" || len(p.files) != 2 || p.files[0].file.Name != "last.bak" || p.files[0].hdr.BackupSetGUID != "full-guid" || p.files[1].hdr.BackupSetGUID != "diff-guid" || p.files[1].kind != "differential" {
		t.Fatalf("unexpected plan %+v", p)
	}
	diff.Files = nil
	if _, err = plan(); err == nil || !strings.Contains(err.Error(), "missing from backup #2") {
		t.Fatalf("missing differential: %v", err)
	}
	full.Databases = nil
	if _, err = plan(); err == nil || !strings.Contains(err.Error(), "not in backup #1") {
		t.Fatalf("missing database: %v", err)
	}
}
