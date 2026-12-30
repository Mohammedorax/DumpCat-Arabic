package mssql

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"dumpcat/internal/engine"
	"dumpcat/internal/store"
)

func recoveryCatalog(dbs, logs int) *engine.PlanInput {
	base := map[string]*Header{}
	at := time.Unix(1600000000, 0).UTC()
	in := &engine.PlanInput{Base: &engine.LogBase{ConsistentAt: at, State: base}, Target: engine.PITRTarget{Type: "latest"}, Loc: time.UTC}
	for i := 0; i < dbs; i++ {
		db := fmt.Sprintf("db_%04d", i)
		base[db] = &Header{Database: db, Type: "full", FirstLSN: "50", LastLSN: "100", RecoveryModel: "FULL", Finish: at}
	}
	for j := 0; j < logs; j++ {
		for i := 0; i < dbs; i++ {
			db := fmt.Sprintf("db_%04d", i)
			f := logFile(int64(j*dbs+i+1), db, fmt.Sprint(100+j*10), fmt.Sprint(110+j*10), at.Add(time.Duration(j+1)*time.Minute))
			in.Files = append(in.Files, f)
		}
	}
	return in
}

func BenchmarkRecoveryCatalog(b *testing.B) {
	for _, n := range []int{1, 50} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			in := recoveryCatalog(n, 48)
			for b.Loop() {
				p, err := (Driver{}).Plan(in)
				if err != nil || len(p.Files) != n*48 || p.Bytes != int64(n*48*100) {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestRecoveryCatalog(t *testing.T) {
	in := recoveryCatalog(2, 3)
	at := in.Base.ConsistentAt
	// Preserve input order for equivalent LSNs, even if the selected
	// file has a larger sequence number. Do not reorder the source slice.
	old := in.Files
	duplicate := logFile(9, "db_0000", "100", "110", old[0].LastTS)
	in.Files = []store.LogFile{old[5], old[3], old[4], duplicate, old[0], old[2], old[1],
		{ID: 20, Meta: map[string]any{"database": 123}}, logFile(21, "db_0000", "80", "100", at)}
	p, err := (Driver{}).Plan(in)
	if err != nil {
		t.Fatal(err)
	}
	st := p.State.(*replayState)
	if !slices.Equal(st.ids["db_0000"], []int64{9, 3, 5}) ||
		!slices.Equal(st.ids["db_0001"], []int64{2, 4, 6}) ||
		!slices.Equal(p.FileIDs(), []int64{2, 3, 4, 5, 6, 9}) ||
		p.Bytes != 600 || len(p.Warnings) > 0 || !p.Coverage.Equal(at.Add(3*time.Minute)) || in.Files[0].ID != 6 {
		t.Fatalf("wrong plan: %+v, ids=%v", p, st.ids)
	}
	// A missing link only interrupts the affected database.
	in.Files = []store.LogFile{old[0], old[1], old[2], old[4], old[5]}
	p, err = (Driver{}).Plan(in)
	if err != nil ||
		!slices.Equal(p.FileIDs(), []int64{1, 2, 3, 5}) || len(p.Warnings) != 1 ||
		!strings.Contains(p.Warnings[0], "db_0001") || !p.Coverage.Equal(at.Add(time.Minute)) {
		t.Fatalf("gap handling: %+v, %v", p, err)
	}
	// Evidence of mark history in another database must still prevent
	// a missing mark from being treated as unknown history.
	in.Target = engine.PITRTarget{Type: "mark", Name: "absent"}
	in.Files = append(old, logFile(33, "other", "100", "110", at, "elsewhere"))
	if _, err := (Driver{}).Plan(in); err == nil || !strings.Contains(err.Error(), "absent") {
		t.Fatalf("missing mark: %v", err)
	}
}
