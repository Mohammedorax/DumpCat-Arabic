package vault

import (
	"context"
	"fmt"
	"testing"
)

func TestVaultPinnedHistory(t *testing.T) {
	for _, count := range []int{0, 1, 15, 16, 17, 100} {
		for _, status := range []string{"received", "canceled", "failed", "waiting", "queued", "sending", "paused", "unknown"} {
			m := &Manager{ctx: context.Background()}
			m.Jobs = []*Job{{ID: "target"}}
			for i := range count {
				key := fmt.Sprint(i)
				m.Archives = append(m.Archives, &Archive{ID: key, Job: "other"})
				m.Transfers = append(m.Transfers, &Transfer{Archive: key, Status: "queued"})
			}
			m.Archives = append(m.Archives, &Archive{ID: "duplicate", Job: "other"}, &Archive{ID: "duplicate", Job: "target"}, &Archive{ID: "mine", Job: "target"})
			m.Transfers = append(m.Transfers, &Transfer{Archive: "missing", Status: "queued"}, &Transfer{Archive: "duplicate", Status: "queued"}, &Transfer{Archive: "mine", Status: "received"}, &Transfer{Archive: "mine", Status: status})
			for _, job := range []string{"other", "target", "absent"} {
				want := false
				for _, tr := range m.Transfers {
					if a := m.archive(tr.Archive); a != nil && a.Job == job && pending(tr) {
						want = true
						break
					}
				}
				if got := m.pinned(job); got != want {
					t.Fatalf("count=%d status=%s job=%s got=%v want=%v", count, status, job, got, want)
				}
			}
			if status != "received" && status != "canceled" {
				if _, err := m.Do(Request{Action: "delete", ID: "target"}); err == nil || len(m.Jobs) != 1 || m.Jobs[0].ID != "target" {
					t.Fatal("pending transfer did not protect job")
				}
			}
		}
	}
}
