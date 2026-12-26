package store

import (
	"database/sql"
	"testing"
	"time"
)

func TestRecoveryCoverage(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Store{db: db}
	_, err = db.Exec(`CREATE TABLE runs(id,job_id,server_id,method);
 CREATE TABLE drill_runs(id,run_id,job_id,status,finished_at,databases);
 INSERT INTO runs VALUES (20,1,4,'mssql'),(21,1,4,'mssql'),(22,1,9,'mssql');
 INSERT INTO drill_runs VALUES
 (11,20,1,'passed',100,'[{"name":"Alpha"}]'),
 (12,21,1,'passed',150,'[{"name":"عربي"}]'),
 (13,21,1,'failed',190,'[{"name":"Alpha"}]'),
 (14,22,1,'passed',200,'[{"name":"Alpha"},{"name":"Missing"}]');`)
	if err != nil {
		t.Fatal(err)
	}
	j := &Job{ID: 1, ServerID: 4, Method: "mssql", DBMode: "include", Databases: []string{"Alpha", "عربي", "Missing"}}
	r := &Run{ID: 21, ServerID: &j.ServerID, Method: "mssql", StartedAt: time.Now(), Status: StatusSuccess, VerifyStatus: "ok", Databases: []DBEntry{{Name: "Alpha"}, {Name: "عربي"}, {Name: "Removed"}}}
	v, err := s.RecoveryCoverage(j, r)
	if err != nil || len(v) != 3 || v[0].TestedCurrent || !v[0].LastFailed || v[0].DrillID != 11 || !v[1].TestedCurrent || v[1].DrillID != 12 || v[1].LastFailed || !v[2].Missing || v[2].BackupID != 0 || v[2].DrillID != 0 {
		t.Fatalf("%+v err=%v", v, err)
	}
	j.DBMode = "exclude"
	j.Databases = []string{"Alpha", "Removed"}
	r.Status = StatusPartial
	v, err = s.RecoveryCoverage(j, r)
	if err != nil || len(v) != 1 || v[0].Name != "عربي" || !v[0].Partial {
		t.Fatalf("%+v err=%v", v, err)
	}
	j.DBMode = "include"
	v, err = s.RecoveryCoverage(j, nil)
	if err != nil || len(v) != 2 || !v[0].Missing || v[0].TestedCurrent {
		t.Fatalf("%+v err=%v", v, err)
	}
}
