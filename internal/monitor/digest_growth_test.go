package monitor

import (
	"fmt"
	"testing"
	"time"

	"dumpcat/internal/store"
)

func TestDigestGrowthParity(t *testing.T) {
	e := newEnv(t)
	j := e.job(t, "test-growth", "", false)
	from := at("2026-10-20 10:00")
	to := from.Add(24 * time.Hour)
	for i, c := range []struct {
		hours                int
		status, method, kind string
		size                 int64
	}{
		{-1, "failed", j.Method, "full", 1},
		{-1, "success", j.Method, "full", 2},
		{-1, "partial", j.Method, "full", 3},
		{0, "deleted", "physical", "full", 4},
		{1, "success", "physical", "full", 5},
		{2, "partial", j.Method, "full", 0},
		{3, "success", j.Method, "incremental", 6},
		{24, "success", j.Method, "full", 7},
	} {
		r := store.Run{UUID: fmt.Sprint(i), JobID: &j.ID, Method: c.method, Type: c.kind, Status: c.status, SizeBytes: c.size, StartedAt: from.Add(time.Duration(c.hours) * time.Hour)}
		if err := e.st.CreateRun(&r); err != nil {
			t.Fatal(err)
		}
		last, size, prev := e.st.DigestGrowth(j.ID, j.Method, from, to)
		want := startOf(e.st.LastSuccessfulRun(j.ID, j.Method))
		full := func(at time.Time) int64 {
			if f := e.st.LastFullBefore(j.ID, at); f != nil {
				return f.SizeBytes
			}
			return 0
		}
		if (last == nil) != (want == nil) || last != nil && !last.Equal(*want) || size != full(to) || prev != full(from) {
			t.Fatalf("step %d history mismatch", i)
		}
	}
}
