package mssql

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"os"
	"strconv"
	"strings"
	"testing"

	"dumpcat/internal/store"
)

func TestContentBatchRejectsMissingResult(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// SQLite returns only the final result set for this batch.
	if err := contentBatch(t.Context(), db, []string{"(SELECT 1 AS x)", "(SELECT 2 AS x)"}, sha256.New()); err == nil || !strings.Contains(err.Error(), "missing result") {
		t.Fatalf("expected missing result, got %v", err)
	}
}

func TestContentBatchE2E(t *testing.T) {
	dsn := os.Getenv("DUMPCAT_E2E_MSSQL")
	if dsn == "" {
		t.Skip("set DUMPCAT_E2E_MSSQL for a disposable SQL Server")
	}
	at := strings.LastIndex(dsn, "@")
	if at < 0 {
		t.Fatal("missing server")
	}
	user, pass, _ := strings.Cut(dsn[:at], ":")
	host, portS, _ := strings.Cut(dsn[at+1:], ":")
	port, err := strconv.Atoi(portS)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	db, err := Open(ctx, &store.Server{Engine: store.EngineMSSQL, Host: host, Port: port, Username: user, Password: pass}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tables := []string{"(SELECT 1 AS id, N'مرحبا' AS txt) AS a", "(SELECT 1 AS n WHERE 0=1) AS b", "(SELECT NULL AS z, 0x00FF AS payload) AS c"}
	want, got := sha256.New(), sha256.New()
	for _, table := range tables {
		if err := contentBatch(ctx, db, []string{table}, want); err != nil {
			t.Fatal(err)
		}
	}
	if err := contentBatch(ctx, db, tables, got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Sum(nil), want.Sum(nil)) {
		t.Fatal("batched and individual results differ")
	}
	tables[1] = "(SELECT 1/0 AS n) AS bad"
	if err := contentBatch(ctx, db, tables, sha256.New()); err == nil {
		t.Fatal("ignored a failed statement")
	}
}
