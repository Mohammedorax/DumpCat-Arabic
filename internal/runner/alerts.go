package runner

import (
	"dumpcat/internal/store"
	"time"
)

type backupIncident struct {
	status, problem string
	sent            time.Time
	repeated        int
}

// A changed error is always a new alert. Aggregate identical retries for
// ten minutes, and report recovery even when routine successes are muted.
func (r *Runner) backupAlert(job int64, status, problem string, at time.Time) (send, recovered bool, repeats int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	prev, open := r.incidents[job]
	if status == store.StatusSuccess {
		delete(r.incidents, job)
		return true, open, prev.repeated
	}
	if r.incidents == nil {
		r.incidents = map[int64]backupIncident{}
	}
	same := open && prev.status == status && prev.problem == problem
	if same && at.Sub(prev.sent) < 10*time.Minute {
		prev.repeated++
		r.incidents[job] = prev
		return false, false, 0
	}
	r.incidents[job] = backupIncident{status: status, problem: problem, sent: at}
	if same {
		return true, false, prev.repeated
	}
	return true, false, 0
}
