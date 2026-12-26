//go:build !windows

package runner

import (
	"time"

	"dumpcat/internal/store"
)

func (r *Runner) claimDesktopBackup(_ *store.Job, _, _ string, _ time.Time) (func(bool), error) {
	return nil, nil
}
