package runner

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"dumpcat/internal/store"
	"dumpcat/internal/tasklog"
)

// chain = one full backup and the incrementals based on it.
type chain struct {
	full    *store.Run // may be nil for orphan incrementals
	members []*store.Run
	key     int64
	start   time.Time // time of the full (or first member)
	newest  time.Time
}

func buildChains(runs []store.Run) []*chain {
	byKey := map[int64]*chain{}
	var order []*chain
	for i := range runs {
		r := &runs[i]
		key := r.ID
		if store.Chained(r.Type) && r.BaseID != nil {
			key = *r.BaseID
		}
		c, ok := byKey[key]
		if !ok {
			c = &chain{key: key}
			byKey[key] = c
			order = append(order, c)
		}
		c.members = append(c.members, r)
		if r.ID == key && r.Type == store.TypeFull {
			c.full = r
		}
	}
	for _, c := range order {
		sort.Slice(c.members, func(i, j int) bool { return c.members[i].StartedAt.Before(c.members[j].StartedAt) })
		c.start = c.members[0].StartedAt
		if c.full != nil {
			c.start = c.full.StartedAt
		}
		c.newest = c.members[len(c.members)-1].StartedAt
	}
	sort.Slice(order, func(i, j int) bool { return order[i].start.After(order[j].start) })
	return order
}

// keepSet decides which chains (sorted newest first) are retained.
func keepSet(chains []*chain, p store.Retention, now time.Time, loc *time.Location) map[int64]bool {
	keep := map[int64]bool{}
	if len(chains) == 0 {
		return keep
	}
	if p.IsZero() {
		for _, c := range chains {
			keep[c.key] = true
		}
		return keep
	}
	keep[chains[0].key] = true // never delete the newest backup
	for i, c := range chains {
		if p.KeepLast > 0 && i < p.KeepLast {
			keep[c.key] = true
		}
		if p.KeepDays > 0 && c.newest.After(now.AddDate(0, 0, -p.KeepDays)) {
			keep[c.key] = true
		}
	}
	bucket := func(n int, f func(t time.Time) string) {
		if n <= 0 {
			return
		}
		seen := map[string]bool{}
		for _, c := range chains {
			k := f(c.start.In(loc))
			if seen[k] {
				continue
			}
			if len(seen) >= n {
				break
			}
			seen[k] = true
			keep[c.key] = true
		}
	}
	bucket(p.KeepDaily, func(t time.Time) string { return t.Format("2006-01-02") })
	bucket(p.KeepWeekly, func(t time.Time) string { y, w := t.ISOWeek(); return fmt.Sprintf("%d-W%02d", y, w) })
	bucket(p.KeepMonthly, func(t time.Time) string { return t.Format("2006-01") })
	return keep
}

func hasOKLocation(r *store.Run, storageID int64) *store.RunLocation {
	for i := range r.Locations {
		l := &r.Locations[i]
		if l.StorageID != nil && *l.StorageID == storageID && l.Status == store.LocOK {
			return l
		}
	}
	return nil
}

func targetRetention(job *store.Job, target store.JobTarget) store.Retention {
	if target.Retention != nil {
		return *target.Retention
	}
	return job.Retention
}

func hasRetention(job *store.Job) bool {
	for _, target := range job.Targets {
		if !targetRetention(job, target).IsZero() {
			return true
		}
	}
	return false
}

// applyRetention deletes expired backups per storage target.
func (r *Runner) applyRetention(ctx context.Context, job *store.Job, lg *tasklog.Logger) {
	// With no effective policy, skip the catalog lock and the full backup history.
	if !hasRetention(job) {
		return
	}
	r.catalogMu.Lock()
	defer r.catalogMu.Unlock()
	runs, err := r.Store.RetentionCandidates(job.ID)
	if err != nil {
		lg.Printf("retention: %v", err)
		return
	}
	loc := r.location()
	now := time.Now()
	for _, t := range job.Targets {
		policy := targetRetention(job, t)
		if policy.IsZero() {
			continue
		}
		var onStorage []store.Run
		for _, run := range runs {
			if hasOKLocation(&run, t.StorageID) != nil {
				onStorage = append(onStorage, run)
			}
		}
		chains := buildChains(onStorage)
		// Only chains whose full backup is on this storage are restorable from
		// it; they alone count for keep rules (and "never delete the newest").
		var complete, orphans []*chain
		for _, c := range chains {
			if c.full != nil {
				complete = append(complete, c)
			} else {
				orphans = append(orphans, c)
			}
		}
		// A catalog row on an offline, repointed or damaged destination
		// cannot displace the previous recovery chain.
		if len(complete) > 0 {
			newest := complete[0].full
			if err := r.checkLocation(ctx, newest, hasOKLocation(newest, t.StorageID), true); err != nil {
				lg.Printf("Retention skipped on storage #%d: %v", t.StorageID, err)
				continue
			}
		}
		keep := keepSet(complete, policy, now, loc)
		protectVerifiedFull(complete, keep, t.StorageID)
		var oldestKept time.Time
		for _, c := range complete {
			if keep[c.key] && (oldestKept.IsZero() || c.start.Before(oldestKept)) {
				oldestKept = c.start
			}
		}
		for _, c := range orphans {
			// incrementals without their full here: keep while within the
			// retained window, drop once older than every kept full
			if c.members[0].BaseID == nil || oldestKept.IsZero() || !c.start.Before(oldestKept) {
				keep[c.key] = true
			}
		}
		var expired []*chain
		for _, c := range chains {
			if keep[c.key] {
				continue
			}
			busy := false
			for _, m := range c.members {
				if r.runInUse(m.ID) {
					busy = true
				}
			}
			if busy {
				lg.Printf("Retention: skipping chain #%d because it is being restored/verified", c.key)
				continue
			}
			expired = append(expired, c)
		}
		if len(expired) == 0 {
			continue
		}
		st, err := r.Store.GetStorage(t.StorageID)
		if err != nil {
			continue
		}
		backend, err := r.Storage.Get(st)
		if err != nil {
			lg.Printf("retention %s: %v", st.Name, err)
			continue
		}
		lg.Printf("Retention on %s: keeping %d, deleting %d (chains)", st.Name, len(chains)-len(expired), len(expired))
		for _, c := range expired {
			// delete incrementals first, newest first
			for i := len(c.members) - 1; i >= 0; i-- {
				m := c.members[i]
				l := hasOKLocation(m, t.StorageID)
				if l == nil {
					continue
				}
				// A child may live on a different target or have the same timestamp.
				fresh, e := r.Store.GetRun(m.ID)
				if e != nil || r.runInUse(m.ID) {
					break
				}
				deps, e := r.Store.Dependents(m.ID)
				if e != nil || len(deps) > 0 && !r.hasSurvivingCopy(ctx, fresh, l.ID) {
					lg.Printf("Retention: cannot prove that backup #%d is no longer needed", m.ID)
					break
				}
				if err := checkRunDirectory(ctx, fresh, l, backend); err != nil {
					lg.Printf("retention: %v", err)
					break
				}
				if err := r.distinctLocation(fresh, l); err != nil {
					lg.Printf("retention: %v", err)
					break
				}
				if ctx.Err() != nil {
					return
				}
				if err := backend.DeleteDir(ctx, l.Path); err != nil {
					lg.Printf("  could not delete %s: %v", l.Path, err)
					break
				}
				if err := r.Store.DeleteLocation(l.ID); err != nil {
					lg.Printf("retention: %v", err)
					break
				}
				lg.Printf("  deleted %s (backup #%d)", l.Path, m.ID)
				r.markDeletedIfEmpty(m.ID)
			}
		}
	}
}

func (r *Runner) markDeletedIfEmpty(runID int64) {
	run, err := r.Store.GetRun(runID)
	if err != nil {
		return
	}
	for _, l := range run.Locations {
		if l.Status == store.LocOK {
			return
		}
	}
	run.Status = store.StatusDeleted
	_ = r.Store.UpdateRun(run)
}

// DeleteRun removes a backup from one location (locationID>0) or all
// locations. Dependent incrementals block deletion unless cascade is set.
func (r *Runner) DeleteRun(ctx context.Context, runID, locationID int64, cascade bool) error {
	r.catalogMu.Lock()
	defer r.catalogMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	run, err := r.Store.GetRun(runID)
	if err != nil {
		return err
	}
	if locationID < 0 || (locationID != 0 && cascade) {
		return errors.New("راجع نطاق الحذف")
	}
	if locationID != 0 {
		if !r.hasSurvivingCopy(ctx, run, locationID) {
			return errors.New("لا يمكن حذف آخر نسخة متاحة من قائمة الوجهات")
		}
		if err := r.checkDeletion(ctx, run, locationID); err != nil {
			return err
		}
		return r.deleteLocations(ctx, run, locationID)
	}
	deps, err := r.Store.Dependents(runID)
	if err != nil {
		return err
	}
	if len(deps) > 0 && !cascade {
		return fmt.Errorf("%d incremental backup(s) depend on this one — choose to delete the whole chain", len(deps))
	}

	// Check the entire plan before touching files. A parent and its base
	// can both refer to the same run, and imported timestamps can tie.
	children := map[int64][]*store.Run{}
	for i := range deps {
		d := &deps[i]
		for _, p := range []*int64{d.ParentID, d.BaseID} {
			if p != nil {
				children[*p] = append(children[*p], d)
			}
		}
	}
	var order []*store.Run
	visiting, done := map[int64]bool{}, map[int64]bool{}
	var visit func(*store.Run) error
	visit = func(x *store.Run) error {
		if done[x.ID] {
			return nil
		}
		if visiting[x.ID] {
			return errors.New("تعذر الحذف بسبب حلقة في سلسلة النسخ")
		}
		visiting[x.ID] = true
		if err := r.checkDeletion(ctx, x, 0); err != nil {
			return err
		}
		for _, child := range children[x.ID] {
			if err := visit(child); err != nil {
				return err
			}
		}
		done[x.ID] = true
		order = append(order, x)
		return nil
	}
	if err := visit(run); err != nil {
		return err
	}
	for _, x := range order {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := r.deleteLocations(ctx, x, 0); err != nil {
			return err
		}
	}
	return nil
}

func (r *Runner) checkDeletion(ctx context.Context, run *store.Run, locationID int64) error {
	if run.Status == store.StatusRunning || run.Status == store.StatusQueued {
		return errors.New("the backup is running — cancel it first")
	}
	if r.runInUse(run.ID) {
		return errors.New("the backup is being restored/verified/copied — try again later")
	}
	found := locationID == 0
	for _, l := range run.Locations {
		if locationID != 0 && l.ID != locationID {
			continue
		}
		found = true
		if l.Status == store.LocOK {
			if err := r.checkLocation(ctx, run, &l, false); err != nil {
				return err
			}
			if err := r.distinctLocation(run, &l); err != nil {
				return err
			}
		}
	}
	if !found {
		return errors.New("هذه الوجهة غير مسجلة للنسخة")
	}
	return nil
}

func (r *Runner) deleteLocations(ctx context.Context, run *store.Run, locationID int64) error {
	runID := run.ID
	if r.runInUse(runID) {
		return errors.New("النسخة قيد الاستخدام")
	}
	var errs []error
	for _, l := range run.Locations {
		if locationID > 0 && l.ID != locationID {
			continue
		}
		if l.Status == store.LocOK && l.StorageID != nil {
			if err := r.distinctLocation(run, &l); err != nil {
				return err
			}
			st, err := r.Store.GetStorage(*l.StorageID)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			{
				b, err := r.Storage.Get(st)
				if err == nil {
					err = checkRunDirectory(ctx, run, &l, b)
					if err == nil {
						err = b.DeleteDir(ctx, l.Path)
					}
				}
				if err != nil {
					errs = append(errs, fmt.Errorf("%s: %w", l.StorageName, err))
					continue
				}
			}
		}
		if err := r.Store.DeleteLocation(l.ID); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	fresh, err := r.Store.GetRun(runID)
	if err != nil {
		return err
	}
	if len(fresh.Locations) == 0 {
		if fresh.Status == store.StatusFailed || fresh.Status == store.StatusCanceled {
			return r.Store.DeleteRunRow(runID)
		}
		fresh.Status = store.StatusDeleted
		return r.Store.UpdateRun(fresh)
	} else {
		r.markDeletedIfEmpty(runID)
		return r.Store.RefreshCopyChecks(runID)
	}
}

// expiredLogFiles returns the archived files no kept backup can replay: a
// file archived before a backup started was closed before it, so it only
// holds events the backup already contains. Archive times are used because
// event times are not monotonic. Without kept backups nothing expires;
// pinned files (PostgreSQL timeline history) never do.
func expiredLogFiles(files []store.LogFile, kept []store.Run) []store.LogFile {
	if len(kept) == 0 || len(files) == 0 {
		return nil
	}
	oldest := kept[0].StartedAt
	for _, k := range kept[1:] {
		if k.StartedAt.Before(oldest) {
			oldest = k.StartedAt
		}
	}
	oldest = oldest.Truncate(time.Second)
	var out []store.LogFile
	for _, f := range files {
		if f.CreatedAt.Before(oldest) && f.Meta["pinned"] != true {
			out = append(out, f)
		}
	}
	return out
}

// applyLogRetention deletes archived log files that are older than the
// oldest backup kept on each storage (they can no longer be replayed).
func (r *Runner) applyLogRetention(ctx context.Context, job *store.Job, lg *tasklog.Logger) {
	if !r.Store.MayExpireLogs(job) {
		return
	}
	files, err := r.Store.ListLogFiles(job.UUID)
	if err != nil || len(files) == 0 {
		return
	}
	runs, err := r.Store.RetentionCandidates(job.ID)
	if err != nil {
		return
	}
	what := "log file"
	if la := logArchiverOf(job.Method); la != nil {
		what = la.LogInfo().Name
	}
	for _, t := range job.Targets {
		var kept []store.Run
		for _, run := range runs {
			if hasOKLocation(&run, t.StorageID) != nil {
				kept = append(kept, run)
			}
		}
		var here []store.LogFile
		for _, f := range files {
			if f.OKOn(t.StorageID) != nil {
				here = append(here, f)
			}
		}
		var expired []store.LogFile
		for _, f := range expiredLogFiles(here, kept) {
			if !r.logFileInUse(f.ID) {
				expired = append(expired, f)
			}
		}
		if len(expired) == 0 {
			continue
		}
		st, err := r.Store.GetStorage(t.StorageID)
		if err != nil {
			continue
		}
		backend, err := r.Storage.Get(st)
		if err != nil {
			lg.Printf("%s retention %s: %v", what, st.Name, err)
			continue
		}
		deleted := 0
		for _, f := range expired {
			if ctx.Err() != nil {
				return
			}
			if err := backend.DeleteFile(ctx, f.Path); err != nil {
				lg.Printf("  could not delete %s %s: %v", what, f.Path, err)
				continue
			}
			_ = r.Store.DeleteLogLocation(f.OKOn(t.StorageID).ID)
			r.Store.DeleteLogIfOrphan(f.ID)
			deleted++
		}
		lg.Printf("Log retention on %s: deleted %d archived %s file(s) older than the oldest kept backup", st.Name, deleted, what)
	}
}
