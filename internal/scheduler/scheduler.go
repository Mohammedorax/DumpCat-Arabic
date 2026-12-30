// Package scheduler triggers job backups from cron expressions.
package scheduler

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/robfig/cron/v3"

	"dumpcat/internal/runner"
	"dumpcat/internal/store"
)

var parser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// Validate checks a 5-field cron expression or descriptor (@daily, @every 6h...).
func Validate(expr string) error {
	if strings.TrimSpace(expr) == "" {
		return nil
	}
	_, err := parser.Parse(expr)
	if err != nil {
		return errors.New("invalid cron expression: " + err.Error())
	}
	return nil
}

// Parse parses a cron expression or descriptor; nil when expr is empty or invalid.
func Parse(expr string) cron.Schedule {
	if strings.TrimSpace(expr) == "" {
		return nil
	}
	s, err := parser.Parse(expr)
	if err != nil {
		return nil
	}
	return s
}

// Next returns the next n activation times of expr.
func Next(expr string, n int, loc *time.Location) []time.Time {
	s, err := parser.Parse(expr)
	if err != nil {
		return nil
	}
	if loc == nil {
		loc = time.Local
	}
	t := time.Now().In(loc)
	out := make([]time.Time, 0, n)
	for i := 0; i < n; i++ {
		t = s.Next(t)
		if t.IsZero() {
			break
		}
		out = append(out, t)
	}
	return out
}

type Scheduler struct {
	mu      sync.Mutex
	store   *store.Store
	runner  *runner.Runner
	cron    *cron.Cron
	loc     *time.Location
	entries map[int64][]entryRef
	drills  map[int64]cron.EntryID // restore drills (drills.go)
}

type entryRef struct {
	id  cron.EntryID
	typ string
}

func New(st *store.Store, r *runner.Runner) *Scheduler {
	return &Scheduler{store: st, runner: r, entries: map[int64][]entryRef{}}
}

func (s *Scheduler) location() *time.Location {
	if tz := s.store.GetSettings().Timezone; tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	return time.Local
}

// Reload rebuilds all cron entries from the database.
func (s *Scheduler) Reload() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cron != nil {
		s.cron.Stop()
	}
	s.loc = s.location()
	s.cron = cron.New(cron.WithParser(parser), cron.WithLocation(s.loc))
	s.entries = map[int64][]entryRef{}
	s.drills = map[int64]cron.EntryID{}
	jobs, err := s.store.ListJobs()
	if err != nil {
		log.Printf("scheduler: %v", err)
		return
	}
	for _, j := range jobs {
		if !j.Enabled {
			continue
		}
		s.add(j.ID, j.Schedule, store.TypeFull, "")
		if strings.TrimSpace(j.IncrSchedule) != "" {
			switch j.Method {
			case store.MethodPhysical:
				s.add(j.ID, j.IncrSchedule, store.TypeIncremental, j.Schedule)
			case store.MethodMSSQL:
				s.add(j.ID, j.IncrSchedule, store.TypeDifferential, j.Schedule)
			}
		}
	}
	s.addDrills()
	// housekeeping every hour
	s.cron.AddFunc("17 * * * *", func() { s.runner.Housekeeping() })
	s.cron.Start()
}

func (s *Scheduler) add(jobID int64, expr, typ, fullExpr string) {
	expr = strings.TrimSpace(expr)
	if expr == "" {
		return
	}
	var full cron.Schedule
	if strings.TrimSpace(fullExpr) != "" {
		full, _ = parser.Parse(fullExpr)
	}
	loc := s.loc
	id, err := s.cron.AddFunc(expr, func() {
		if s.store.MaintenanceActive() {
			return
		}
		// When the full and the incremental schedule fire in the same minute,
		// only the full runs (the two cron entries race otherwise).
		if full != nil {
			m := time.Now().In(loc).Truncate(time.Minute)
			if full.Next(m.Add(-time.Second)).Equal(m) {
				return
			}
		}
		if _, err := s.runner.StartBackup(jobID, typ, "schedule", "scheduler"); err != nil {
			if errors.Is(err, runner.ErrJobRunning) {
				log.Printf("scheduler: job %d is already running, skipping this %s run", jobID, typ)
				return
			}
			log.Printf("scheduler: job %d: %v", jobID, err)
		}
	})
	if err != nil {
		log.Printf("scheduler: job %d cron %q: %v", jobID, expr, err)
		return
	}
	s.entries[jobID] = append(s.entries[jobID], entryRef{id, typ})
}

// NextRun returns the next scheduled time of a job (zero if none).
func (s *Scheduler) NextRun(jobID int64) (time.Time, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cron == nil {
		return time.Time{}, ""
	}
	var best time.Time
	typ := ""
	for _, ref := range s.entries[jobID] {
		e := s.cron.Entry(ref.id)
		if e.Next.IsZero() {
			continue
		}
		if best.IsZero() || e.Next.Before(best) {
			best, typ = e.Next, ref.typ
		}
	}
	return best, typ
}

func (s *Scheduler) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cron != nil {
		<-s.cron.Stop().Done()
	}
}

func missedKind(j store.Job, since, now time.Time) string {
	if !j.Enabled || since.IsZero() || !since.Before(now) {
		return ""
	}
	if j.UpdatedAt.After(since) {
		since = j.UpdatedAt
	}
	due := func(expr string) bool {
		plan := Parse(expr)
		if plan == nil {
			return false
		}
		next := plan.Next(since.In(now.Location()))
		return !next.IsZero() && !next.After(now)
	}
	if due(j.Schedule) {
		return store.TypeFull
	}
	if due(j.IncrSchedule) {
		switch j.Method {
		case store.MethodMSSQL:
			return store.TypeDifferential
		case store.MethodPhysical:
			return store.TypeIncremental
		}
	}
	return ""
}

func catchUpWindow(previous, now time.Time, startup bool) bool {
	return !previous.IsZero() && previous.Before(now) && (startup || now.Sub(previous) > 75*time.Second)
}

// Mark a week as covered only after a successful check. Failed checks retry
// the next night, rather than every minute during the maintenance window.
func verificationDue(last *store.Run, now time.Time) bool {
	if last == nil || last.VerifiedAt == nil {
		return true
	}
	delay := 24 * time.Hour
	if last.VerifyStatus == "ok" {
		delay = 7 * 24 * time.Hour
	}
	return !now.Before(last.VerifiedAt.Add(delay))
}

// Maintain coalesces missed slots into one run per job and keeps daily configuration snapshots.
func (s *Scheduler) Maintain(ctx context.Context, dir string) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	stamp := filepath.Join(dir, "last-online")
	previous := time.Time{}
	if data, e := os.ReadFile(stamp); e == nil {
		if n, e := strconv.ParseInt(string(data), 10, 64); e == nil {
			previous = time.Unix(n, 0)
		}
	}
	startup := true
	for {
		if ctx.Err() != nil {
			return
		}
		now := time.Now().In(s.location())
		if !s.store.MaintenanceActive() && catchUpWindow(previous, now, startup) {
			if until := time.Unix(s.store.MaintenanceUntil(), 0).In(now.Location()); until.After(previous) {
				previous = until
			}
			jobs, e := s.store.ListJobs()
			if e == nil {
				for _, j := range jobs {
					since := previous
					if last := s.store.SchedulerLastRun(j.ID); last != nil && last.StartedAt.After(since) {
						since = last.StartedAt
					}
					kind := missedKind(j, since, now)
					if kind != "" && !s.runner.IsJobRunning(j.ID) {
						if _, e := s.runner.StartBackup(j.ID, kind, "schedule", "catch-up"); e != nil {
							log.Printf("catch-up %d: %v", j.ID, e)
						}
					}
				}
			}
		}
		startup = false
		previous = now
		if e := os.WriteFile(stamp, []byte(strconv.FormatInt(now.Unix(), 10)), 0600); e != nil {
			log.Printf("heartbeat: %v", e)
		}
		snapshots := filepath.Join(dir, "snapshots")
		target := filepath.Join(snapshots, now.Format("2006-01-02")+".db")
		if _, e := os.Stat(target); os.IsNotExist(e) && os.MkdirAll(snapshots, 0700) == nil {
			tmp := target + ".tmp"
			os.Remove(tmp)
			if e := s.store.Snapshot(tmp); e == nil && os.Rename(tmp, target) == nil {
				paths, _ := filepath.Glob(filepath.Join(snapshots, "????-??-??.db"))
				for len(paths) > 7 {
					os.Remove(paths[0])
					paths = paths[1:]
				}
			} else {
				log.Printf("snapshot not saved: %v", e)
			}
		}
		if !s.store.MaintenanceActive() && now.Hour() == 3 && len(s.runner.ActiveTaskTitles()) == 0 {
			jobs, _ := s.store.ListJobs()
			for _, j := range jobs {
				if !j.Enabled {
					continue
				}
				last := s.store.SchedulerLastSuccess(j.ID, j.Method)
				if last == nil || last.VerifyStatus == "running" {
					continue
				}
				if last.ServerID == nil || *last.ServerID != j.ServerID {
					continue
				}
				checked := s.store.SchedulerLastCheck(j.ID)
				if checked != nil && checked.ServerID != nil && *checked.ServerID == j.ServerID && checked.Method == j.Method && !verificationDue(checked, now) {
					continue
				}
				if s.runner.StartVerify(last.ID, 0) == nil {
					break
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
