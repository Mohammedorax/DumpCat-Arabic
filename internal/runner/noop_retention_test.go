package runner

import (
	"testing"

	"dumpcat/internal/store"
	"dumpcat/internal/tasklog"
)

func TestRetentionPolicyOverrides(t *testing.T) {
	on := store.Retention{KeepLast: 1}
	off := store.Retention{}
	for _, tc := range []struct {
		name      string
		policy    store.Retention
		overrides []*store.Retention
		want      bool
	}{
		{"no destinations", on, nil, false},
		{"inherit disabled", off, []*store.Retention{nil}, false},
		{"inherit enabled", on, []*store.Retention{nil}, true},
		{"all disabled", on, []*store.Retention{&off, &off}, false},
		{"later override", off, []*store.Retention{nil, &on}, true},
		{"later inherits", on, []*store.Retention{&off, nil}, true},
		{"days", store.Retention{KeepDays: 1}, []*store.Retention{nil}, true},
		{"daily", store.Retention{KeepDaily: 1}, []*store.Retention{nil}, true},
		{"weekly", store.Retention{KeepWeekly: 1}, []*store.Retention{nil}, true},
		{"monthly", store.Retention{KeepMonthly: 1}, []*store.Retention{nil}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			job := &store.Job{Retention: tc.policy}
			for _, override := range tc.overrides {
				job.Targets = append(job.Targets, store.JobTarget{Retention: override})
			}
			if got := hasRetention(job); got != tc.want {
				t.Fatalf("hasRetention=%v, want %v", got, tc.want)
			}
			if !tc.want {
				// A disabled job must not reach the catalog or any storage backend.
				(&Runner{}).applyRetention(t.Context(), job, tasklog.Discard())
			}
		})
	}
}
