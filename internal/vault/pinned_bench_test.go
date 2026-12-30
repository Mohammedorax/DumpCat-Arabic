package vault

import (
	"context"
	"fmt"
	"testing"
)

func BenchmarkVaultPinned(b *testing.B) {
	for _, n := range []int{10, 5000} {
		for _, active := range []bool{false, true} {
			b.Run(fmt.Sprintf("archive=%d/pending=%t", n, active), func(b *testing.B) {
				m := &Manager{}
				for i := range n {
					key := fmt.Sprintf("archive-%06d", i)
					m.Archives = append(m.Archives, &Archive{ID: key, Job: "other"})
					status := "received"
					if i%2 == 0 {
						status = "canceled"
					}
					if active {
						status = "queued"
					}
					m.Transfers = append(m.Transfers, &Transfer{Archive: key, Status: status})
				}
				for b.Loop() {
					if m.pinned("target") {
						b.Fatal("unexpected pending target")
					}
				}
			})
		}
	}
}

func BenchmarkVaultBlockedDelete(b *testing.B) {
	m := &Manager{ctx: context.Background()}
	m.Jobs = []*Job{{ID: "target"}}
	for i := range 5000 {
		key := fmt.Sprintf("archive-%06d", i)
		job := "other"
		if i == 4999 {
			job = "target"
		}
		m.Archives = append(m.Archives, &Archive{ID: key, Job: job})
		m.Transfers = append(m.Transfers, &Transfer{Archive: key, Status: "queued"})
	}
	for b.Loop() {
		if _, err := m.Do(Request{Action: "delete", ID: "target"}); err == nil || len(m.Jobs) != 1 {
			b.Fatal("lost pending job")
		}
	}
}
