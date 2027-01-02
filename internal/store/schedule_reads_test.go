package store

import (
	"path/filepath"
	"reflect"
	"testing"
)

func TestScheduleSummaryParity(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "test.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, err = s.db.Exec(`INSERT INTO servers(name,created_at,updated_at) VALUES('server',1,1);
INSERT INTO jobs(uuid,name,server_id,method,created_at,updated_at) VALUES('job','job',1,'mssql',1,1)`)
	if err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		a, b := s.LastRun(1), s.SchedulerLastRun(1)
		if (a == nil) != (b == nil) || a != nil && !a.StartedAt.Equal(b.StartedAt) {
			t.Fatal("catch-up mismatch")
		}
		compare := func(a, b *Run) {
			t.Helper()
			if (a == nil) != (b == nil) || a != nil && (a.ID != b.ID || !reflect.DeepEqual(a.ServerID, b.ServerID) || a.Method != b.Method || a.VerifyStatus != b.VerifyStatus || !reflect.DeepEqual(a.VerifiedAt, b.VerifiedAt)) {
				t.Fatalf("mismatch %#v %#v", a, b)
			}
		}
		compare(s.LastSuccessfulRun(1, "mssql"), s.SchedulerLastSuccess(1, "mssql"))
		compare(s.LastVerifiedRun(1), s.SchedulerLastCheck(1))
	}
	check()
	for _, values := range []string{
		"('a',1,1,'mssql','queued',100,'',NULL)",
		"('b',1,1,'mssql','success',10,'ok',20)",
		"('c',1,NULL,'mssql','partial',10,'failed',20)",
		"('d',1,1,'mssql','failed',30,'ok',NULL)",
		"('e',1,1,'other','success',40,'ok',50)",
		"('f',1,1,'mssql','success',60,'running',80)",
	} {
		if _, err := s.db.Exec("INSERT INTO runs(uuid,job_id,server_id,method,status,started_at,verify_status,verified_at) VALUES " + values); err != nil {
			t.Fatal(err)
		}
		check()
	}
}
