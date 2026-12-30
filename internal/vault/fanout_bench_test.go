package vault

import (
	"fmt"
	"path/filepath"
	"testing"

	"dumpcat/internal/store"
)

func BenchmarkVaultFanout(b *testing.B) {
	for _, tc := range []struct {
		devices, history int
		persist          bool
	}{{1, 100, false}, {100, 10000, false}, {250, 10000, false}, {250, 10000, true}} {
		b.Run(fmt.Sprintf("devices=%d/history=%d/save=%t", tc.devices, tc.history, tc.persist), func(b *testing.B) {
			m := &Manager{}
			if tc.persist {
				db, err := store.Open(filepath.Join(b.TempDir(), "state.db"), nil)
				if err != nil {
					b.Fatal(err)
				}
				b.Cleanup(func() { db.Close() })
				m.st = db
			}
			a := &Archive{ID: "new", Name: "new", Size: 1024}
			var devices []string
			for i := range tc.devices {
				device := fmt.Sprintf("device-%04d", i)
				devices = append(devices, device)
				m.Devices = append(m.Devices, &Device{ID: device})
			}
			history := make([]*Transfer, tc.history)
			for i := range history {
				history[i] = &Transfer{ID: fmt.Sprint(i), Archive: "old", Device: devices[i%tc.devices], Status: "received"}
			}
			b.ReportAllocs()
			for b.Loop() {
				m.Transfers = history
				if err := m.queueAll(a, devices); err != nil {
					b.Fatal(err)
				}
				if len(m.Transfers) != len(history)+len(devices) {
					b.Fatal("wrong queue length")
				}
				if tc.persist {
					if err := m.save(); err != nil {
						b.Fatal(err)
					}
				}
			}
		})
	}
}
