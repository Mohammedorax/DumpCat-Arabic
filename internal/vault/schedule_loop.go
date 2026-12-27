package vault

import (
	"github.com/robfig/cron/v3"
	"strings"
	"time"
)

// Device scans and file hashing can take minutes. Never schedule on their loop.
func (m *Manager) scheduleLoop() {
	defer m.wg.Done()
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	last := time.Now()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-tick.C:
		}
		now := time.Now()
		if now.Unix()/60 == last.Unix()/60 {
			continue
		}
		if zone := m.st.GetSettings().Timezone; zone != "" {
			if loc, e := time.LoadLocation(zone); e == nil {
				now = now.In(loc)
			}
		}
		func() {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.ctx.Err() != nil {
				return
			}
			if now.Unix()/60 != last.Unix()/60 {
				if m.st.MaintenanceActive() {
					last = now
					return
				}
				m.afterBackups(last, now)
				for _, j := range m.Jobs {
					if !j.Enabled || j.Schedule == "" || j.Schedule == "@backup" || m.running[j.ID] != nil {
						continue
					}
					due := false
					if sc, e := cron.ParseStandard(j.Schedule); e == nil {
						base := last.In(now.Location())
						if strings.HasPrefix(j.Schedule, "@every ") {
							if j.Last == 0 {
								base = time.Unix(0, 0)
							} else {
								base = time.Unix(j.Last, 0)
							}
						}
						due = !sc.Next(base).After(now)
					}
					if due {
						if e := m.start(j); e != nil {
							j.Error = e.Error()
						}
						m.save()
					}
				}
				last = now
			}

		}()
	}
}
