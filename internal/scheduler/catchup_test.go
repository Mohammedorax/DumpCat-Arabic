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

func TestCatchUpBriefRestart(t *testing.T) {
	now := time.Date(2026, 3, 1, 8, 0, 3, 0, time.UTC)
	since := now.Add(-8 * time.Second)
	j := store.Job{Enabled: true, Method: store.MethodMSSQL, Schedule: "0 8 * * *", IncrSchedule: "0 8 * * *"}
	if !catchUpWindow(since, now, true) || missedKind(j, since, now) != store.TypeFull {
		t.Fatal("lost short restart or full priority")
	}
	if catchUpWindow(since, now, false) || catchUpWindow(now, now, true) || catchUpWindow(time.Time{}, now, true) {
		t.Fatal("unexpected replay")
	}
	j.UpdatedAt = now
	if missedKind(j, since, now) != "" {
		t.Fatal("retroactive job")
	}
}
func TestVerificationDue(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		status string
		age    int
		due    bool
	}{{"failed", 1, false}, {"failed", 24, true}, {"ok", 24, false}, {"ok", 168, true}} {
		at := now.Add(-time.Duration(tc.age) * time.Hour)
		if verificationDue(&store.Run{VerifiedAt: &at, VerifyStatus: tc.status}, now) != tc.due {
			t.Fatal(tc)
		}
	}
	if !verificationDue(nil, now) {
		t.Fatal("interrupted check counted as successful")
	}
}
