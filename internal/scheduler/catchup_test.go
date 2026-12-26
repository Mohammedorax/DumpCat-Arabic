package scheduler

import (
	"dumpcat/internal/store"
	"testing"
	"time"
)

func TestCatchUp(t *testing.T) {
	now := time.Date(2026, 3, 1, 11, 0, 0, 0, time.UTC)
	j := store.Job{Enabled: true, Method: store.MethodMSSQL, Schedule: "0 2 * * *", IncrSchedule: "0 8 * * *"}
	for _, tc := range []struct {
		hours int
		want  string
	}{{1, ""}, {4, store.TypeDifferential}, {40, store.TypeFull}} {
		if v := missedKind(j, now.Add(-time.Duration(tc.hours)*time.Hour), now); v != tc.want {
			t.Fatalf("%d: %q", tc.hours, v)
		}
	}
	j.Enabled = false
	if missedKind(j, now.Add(-72*time.Hour), now) != "" {
		t.Fatal("disabled job scheduled")
	}
}
