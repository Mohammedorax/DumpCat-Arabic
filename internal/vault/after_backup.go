package vault

import "time"

// Called under the manager lock. One pending run per folder job is enough
// even if several database backups complete while that job is busy.
func (m *Manager) afterBackups(last, now time.Time) {
	var jobs []*Job
	for _, j := range m.Jobs {
		if j.Enabled && j.Schedule == "@backup" {
			jobs = append(jobs, j)
		}
	}
	if len(jobs) == 0 {
		// With no subscribers, a future activation should start from the
		// current interval, not from a completion observed before disabling.
		if m.LastDB != 0 || m.LastDBFinished != 0 || len(m.PendingDB) != 0 {
			m.LastDB, m.LastDBFinished, m.PendingDB = 0, 0, nil
			m.save()
		}
		return
	}
	id, finished, err := m.st.LastBackupCompletion(now.Unix())
	if err != nil {
		m.Error = err.Error()
		return
	}
	dirty := false
	if id != 0 && (finished > m.LastDBFinished || finished == m.LastDBFinished && id > m.LastDB) {
		// Older profiles stored only the run ID. Do not replay the last
		// observed backup on upgrade, or historical backups on first use.
		newCompletion := m.LastDBFinished != 0 || finished >= last.Unix() || m.LastDB != 0 && id > m.LastDB
		if newCompletion && id != m.LastDB {
			if m.PendingDB == nil {
				m.PendingDB = make(map[string]bool)
			}
			for _, j := range jobs {
				m.PendingDB[j.ID] = true
			}
		}
		m.LastDB, m.LastDBFinished = id, finished
		dirty = true
	}
	for _, j := range jobs {
		if !m.PendingDB[j.ID] || m.running[j.ID] != nil {
			continue
		}
		if err := m.start(j); err != nil {
			j.Error = err.Error()
		} else {
			delete(m.PendingDB, j.ID)
		}
		dirty = true
	}
	if dirty {
		m.save()
	}
}
