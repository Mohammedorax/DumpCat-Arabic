package store

import (
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
)

func jobsFixture(t testing.TB, n int) *Store {
	s, err := Open(filepath.Join(t.TempDir(), "catalog.db"), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	_, err = s.db.Exec(fmt.Sprintf(`INSERT INTO servers(name,created_at,updated_at) VALUES('test',1,1);
INSERT INTO storages(name,type,created_at,updated_at) VALUES ('one','local',1,1),('two','local',1,1);
WITH RECURSIVE seq(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM seq WHERE x<%d)
INSERT INTO jobs(uuid,name,server_id,method,created_at,updated_at)
SELECT 'id'||x,'job'||x,1,'mssql',1,1 FROM seq;
INSERT INTO job_targets(job_id,storage_id,position,retention) SELECT id,1,2,'{}' FROM jobs;
INSERT INTO job_targets(job_id,storage_id,position) SELECT id,2,1 FROM jobs`, n))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func BenchmarkJobRead(b *testing.B) {
	for _, n := range []int{1, 100, 5000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			s := jobsFixture(b, n)
			for b.Loop() {
				j, err := s.GetJob(int64(n))
				if err != nil || len(j.Targets) != 2 || j.Targets[0].StorageID != 2 || j.Targets[1].Retention == nil {
					b.Fatal(j, err)
				}
			}
		})
	}
}

func TestJobTargetsMatchList(t *testing.T) {
	s := jobsFixture(t, 5)
	if _, err := s.db.Exec("DELETE FROM job_targets WHERE job_id=3 OR (job_id=4 AND storage_id=1)"); err != nil {
		t.Fatal(err)
	}
	all, err := s.ListJobs()
	if err != nil || len(all) != 5 {
		t.Fatal(err)
	}
	for _, full := range all {
		j, err := s.GetJob(full.ID)
		if err != nil || !reflect.DeepEqual(j, &full) {
			t.Fatalf("job %d differs: %v", full.ID, err)
		}
	}
}
