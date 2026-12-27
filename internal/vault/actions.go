package vault

import (
	"dumpcat/internal/folderpack"
	"dumpcat/internal/peer"
	"dumpcat/internal/store"
	"errors"
	"fmt"
	"github.com/robfig/cron/v3"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (m *Manager) Do(r Request) (any, error) {
	switch r.Action {
	case "nearby", "invite", "redeem", "check_invite":
		return m.exchange(r)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx.Err() != nil {
		return nil, m.ctx.Err()
	}
	k := r.ID
	bad := errors.New("العملية غير متاحة أو المعرّف غير صالح")
	switch r.Action {
	case "grant":
		return map[string]bool{"ok": true}, m.grant(m.device(k),r.Selected,r.AllowRun)
	case "remote_run":
		return map[string]bool{"ok": true}, m.requestRun(m.device(k), r.Job.ID)
	case "save":
		if e := m.setJob(r.Job, r.Password); e != nil {
			return nil, e
		}
	case "delete":
		if m.running[k] != nil || m.pinned(k) {
			return nil, bad
		}
		for i, j := range m.Jobs {
			if j.ID == k {
				m.Jobs = append(m.Jobs[:i], m.Jobs[i+1:]...)
				delete(m.Secrets, k)
				break
			}
		}
	case "run":
		j := m.job(k)
		if j == nil {
			return nil, bad
		}
		if e := m.start(j); e != nil {
			return nil, e
		}
	case "stop":
		if cancel := m.running[k]; cancel != nil {
			cancel()
		}
	case "settings":
		if r.Receive == "" {
			r.Receive = filepath.Join(m.root, "Received")
		}
		if !local(r.Receive) || inside(filepath.Join(m.root, "sync"), r.Receive) || r.Retention < 0 || r.Up < 0 || r.Down < 0 || r.Up > 100000000 || r.Down > 100000000 || !(r.Mode == "both" || r.Mode == "send" || r.Mode == "receive") {
			return nil, bad
		}
		if r.Mode == "receive" {
			for _, t := range m.Transfers {
				if pending(t) {
					return nil, errors.New("ألغ عمليات الإرسال أولًا")
				}
			}
		}
		if m.engine != nil && r.Enabled {
			config := m.st.GetSettings()
			now := time.Now()
			if loc, err := time.LoadLocation(config.Timezone); config.Timezone != "" && err == nil {
				now = now.In(loc)
			}
			up, down := limits(config, now.Hour(), r.Up, r.Down)
			if e := m.engine.Limits(up, down); e != nil {
				return nil, e
			}
		}
		m.Settings = r.Settings
		if !m.Enabled && m.engine != nil {
			m.engine.Close()
			m.engine = nil
			m.ID = ""
			for _, d := range m.Devices {
				d.Online = false
			}
		}
		m.Error = ""
	case "pair":
		k = strings.ToUpper(strings.TrimSpace(k))
		if !validDevice.MatchString(k) || m.engine == nil || m.device(k) != nil || k == m.ID {
			return nil, bad
		}
		if r.Name == "" {
			r.Name = k[:7]
		}
		if e := m.engine.Pair(k, r.Name, m.out(k), m.in(k)); e != nil {
			return nil, e
		}
		m.Devices = append(m.Devices, &Device{ID: k, Name: r.Name})
	case "remove":
		if m.engine == nil || m.device(k) == nil {
			return nil, bad
		}
		if e := m.engine.Remove(k); e != nil {
			return nil, e
		}
		for i, d := range m.Devices {
			if d.ID == k {
				m.Devices = append(m.Devices[:i], m.Devices[i+1:]...)
				break
			}
		}
		for _, j := range m.Jobs {
			var ds []string
			for _, d := range j.Devices {
				if d != k {
					ds = append(ds, d)
				}
			}
			j.Devices = ds
		}
		for _, t := range m.Transfers {
			if t.Device == k && pending(t) {
				t.Status = "canceled"
			}
		}
		if e := os.Rename(filepath.Dir(m.out(k)), filepath.Join(m.root, "revoked-"+id())); e != nil && !os.IsNotExist(e) {
			m.Error = e.Error()
		}
	case "send":
		a := m.archive(k)
		if a == nil {
			return nil, bad
		}
		if e := m.queue(a, r.Device); e != nil {
			return nil, e
		}
	case "priority":
		for _, t := range m.Transfers {
			if t.ID == k && t.Status == "queued" {
				t.Priority = !t.Priority
				return map[string]bool{"ok": true}, m.save()
			}
		}
		return nil, bad
	case "pause", "resume", "cancel":
		found := false
		for _, t := range m.Transfers {
			if t.ID != k || !pending(t) {
				continue
			}
			found = true
			if m.engine != nil && (t.Status == "sending" || t.Status == "paused" || t.Status == "waiting") {
				if e := m.engine.Pause(t.Device, r.Action == "pause"); e != nil {
					return nil, e
				}
			}
			switch r.Action {
			case "pause":
				t.Status = "paused"
			case "cancel":
				t.Status = "canceled"
				clean(m.out(t.Device), k)
			case "resume":
				t.Status = "queued"
				t.Error = ""
			}
		}
		if !found {
			return nil, bad
		}
	case "list", "restore":
		a := m.archive(k)
		if a == nil || m.restoring {
			return nil, bad
		}
		if r.Action == "list" {
			list, e := folderpack.List(a.File, r.Password)
			return map[string]any{"files": list}, e
		}
		if !local(r.Dest) || inside(m.root, r.Dest) {
			return nil, bad
		}
		m.restoring = true
		m.Restore = "running"
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			err := folderpack.Restore(m.ctx, a.File, r.Dest, r.Password, r.Selected)
			m.mu.Lock()
			defer m.mu.Unlock()
			m.restoring = false
			m.Restore = "اكتملت الاستعادة إلى " + r.Dest
			if err != nil {
				m.Restore = "فشلت الاستعادة: " + err.Error()
				m.report("file_restore", "failed")
			} else {
				m.report("file_restore", "success")
			}
			m.save()
		}()
	default:
		return nil, bad
	}
	return map[string]bool{"ok": true}, m.save()
}
func (m *Manager) loop() {
	defer m.wg.Done()
	defer func() {
		if m.engine != nil {
			m.engine.Close()
		}
	}()
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	last := time.Now()
	retry := time.Time{}
	var prev *peer.Engine
	var oldUp, oldDown int
	var oldConfig Settings
	for {
		m.mu.Lock()
		now := time.Now()
		config := m.st.GetSettings()
		if z := config.Timezone; z != "" {
			if loc, err := time.LoadLocation(z); err == nil {
				now = now.In(loc)
			}
		}
		if now.Unix()/60 != last.Unix()/60 {
			var db bool
			for _, j := range m.Jobs {
				if j.Enabled && j.Schedule == "@backup" {
					db = true
				}
			}
			var changed bool
			if db {
				runs, _, e := m.st.ListRuns(store.RunFilter{Status: store.StatusSuccess, Limit: 1})
				if e == nil && len(runs) > 0 && runs[0].ID > m.LastDB {
					changed = m.LastDB != 0 || runs[0].StartedAt.After(last)
					m.LastDB = runs[0].ID
					m.save()
				}
			}
			for _, j := range m.Jobs {
				if !j.Enabled || j.Schedule == "" || m.running[j.ID] != nil {
					continue
				}
				due := changed && j.Schedule == "@backup"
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
		if m.Enabled && m.engine == nil && now.After(retry) {
			m.mu.Unlock()
			e, err := peer.Start(m.ctx, filepath.Join(m.root, "transport"))
			m.mu.Lock()
			if err != nil {
				m.Error = fmt.Sprint(err)
				retry = now.Add(time.Minute)
			} else if !m.Enabled {
				e.Close()
			} else {
				m.engine = e
				m.ID = e.ID()
				m.Error = ""
				for _, d := range m.Devices {
					if err = e.Pair(d.ID, d.Name, m.out(d.ID), m.in(d.ID)); err != nil {
						m.Error = err.Error()
					}
				}
			}
		}
		if m.engine != nil {
			up, down := limits(config, now.Hour(), m.Up, m.Down)
			if prev != m.engine || oldUp != up || oldDown != down || oldConfig != m.Settings {
				if err := m.engine.Limits(up, down); err != nil {
					m.Error = err.Error()
				} else {
					oldUp, oldDown, prev, oldConfig = up, down, m.engine, m.Settings
				}
			}
		}
		e := m.engine
		devices := append([]*Device(nil), m.Devices...)
		m.mu.Unlock()
		if e != nil {
			for _, d := range devices {
				if m.ctx.Err() != nil {
					return
				}
				m.tickDevice(d, e)
			}
		}
		select {
		case <-m.ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func limits(s store.Settings, hour, up, down int) (int, int) {
	start, end := s.WorkFrom, s.WorkUntil
	if s.WorkHours && (start < end && hour >= start && hour < end || start > end && (hour >= start || hour < end)) {
		if s.WorkUp > 0 && (up == 0 || s.WorkUp < up) {
			up = s.WorkUp
		}
		if s.WorkDown > 0 && (down == 0 || s.WorkDown < down) {
			down = s.WorkDown
		}
	}
	return up, down
}
