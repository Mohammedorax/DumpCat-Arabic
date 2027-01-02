package update

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// maxAttempts is how many times a new version may fail to start before rollback.
const maxAttempts = 3

type Boot struct {
	dataDir string
	version string
	exe     string
	p       *Pending
	done    bool
	err     error
}

// Validate paths before using a recovery record to replace files.
func (p *Pending) validate(dataDir, exe, db string) error {
	name := filepath.Base(p.Snapshot)
	if p.Exe != exe || p.DBPath != db || db == "" || exe == "" || p.NewExe != NewPath(exe) ||
		p.Snapshot != filepath.Join(Dir(dataDir), name) || !strings.HasPrefix(name, "dumpcat-") || !strings.HasSuffix(name, ".db") ||
		(p.Kind != "update" && p.Kind != "rollback") || p.FromVersion == "" || p.ToVersion == "" ||
		(p.Kind == "update" && p.Previous != PreviousExe(dataDir)) || (p.Kind == "rollback" && p.Previous != "") {
		return errors.New("invalid pending update paths or version")
	}
	return nil
}

func clearPendingChecked(dataDir string) error {
	err := os.Remove(filepath.Join(Dir(dataDir), "pending.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func finishChange(dir string, r *Result) error {
	if err := SaveResult(dir, r); err != nil {
		return err
	}
	return clearPendingChecked(dir)
}

// StartBoot runs before opening the database. A committed rollback intent
// must be completed before allowing the failed binary to use the restored DB.
func StartBoot(dataDir, version, exe string, dbPath ...string) *Boot {
	b := &Boot{dataDir: dataDir, version: version, exe: exe}
	p, err := LoadPending(dataDir)
	if err != nil {
		b.err = err
		return b
	}
	if p == nil {
		Cleanup(exe)
		return b
	}
	db := p.DBPath
	if len(dbPath) > 0 {
		db = dbPath[0]
	}
	if b.err = p.validate(dataDir, exe, db); b.err != nil {
		return b
	}
	if p.Restoring {
		if p.Kind == "update" && version == p.FromVersion && p.FromVersion != p.ToVersion {
			// The swap succeeded, but the previous process stopped before finalization.
			b.err = finishChange(dataDir, &Result{Kind: p.Kind, Status: "rolled_back", FromVersion: p.FromVersion, ToVersion: p.ToVersion, By: p.By})
			return b
		}
		if (p.Kind == "update" && version == p.ToVersion) || (p.Kind == "rollback" && version == p.FromVersion) {
			b.p = p
			return b
		}
		if version != p.ToVersion {
			b.err = errors.New("unexpected binary version during recovery")
			return b
		}
	}
	Cleanup(exe)
	if p.ToVersion != version {
		if version != p.FromVersion {
			b.err = errors.New("unexpected binary version during update")
			return b
		}
		b.err = finishChange(dataDir, &Result{Kind: p.Kind, Status: "failed", FromVersion: p.FromVersion, ToVersion: p.ToVersion, Message: "the binary was not installed; still running " + version, By: p.By})
		return b
	}
	p.Attempts++
	if b.err = SavePending(dataDir, p); b.err == nil {
		b.p = p
	}
	return b
}

func (b *Boot) Err() error   { return b.err }
func (b *Boot) Active() bool { return b.p != nil && !b.done }
func (b *Boot) retry() bool {
	return b.p.Restoring && (b.p.Kind == "update" || b.version == b.p.FromVersion)
}
func (b *Boot) GaveUp() bool { return b.Active() && (b.retry() || b.p.Attempts > maxAttempts) }
func (b *Boot) Attempts() int {
	if b.p == nil {
		return 0
	}
	return b.p.Attempts
}

// Healthy commits the result before discarding recovery files.
func (b *Boot) Healthy() []Deferred {
	if !b.Active() || b.retry() {
		return nil
	}
	b.done = true
	p := b.p
	r := &Result{Kind: p.Kind, Status: "success", FromVersion: p.FromVersion, ToVersion: p.ToVersion, Snapshot: p.Snapshot, By: p.By}
	if p.Kind == "rollback" {
		r.Status = "rolled_back"
		r.Message = "rolled back by " + p.By
	}
	if b.err = finishChange(b.dataDir, r); b.err != nil {
		return nil
	}
	if p.Kind == "rollback" {
		os.Remove(PreviousExe(b.dataDir))
		os.Remove(PreviousExe(b.dataDir) + ".tmp")
	}
	return p.Deferred
}

// Fail retains the intent until both replacements and result recording succeed.
func (b *Boot) Fail(reason string) (bool, error) {
	if !b.Active() {
		return false, b.err
	}
	b.done = true
	p := b.p
	r := &Result{Kind: p.Kind, Status: "failed", FromVersion: p.FromVersion, ToVersion: p.ToVersion, By: p.By}
	if p.Kind == "rollback" && !b.retry() {
		r.Message = "the previous version did not start: " + reason
		return false, finishChange(b.dataDir, r)
	}
	if err := applyRecovery(b.dataDir, p); err != nil {
		r.Message = fmt.Sprintf("rollback failed (%s): %v", reason, err)
		return false, errors.Join(err, SaveResult(b.dataDir, r))
	}
	if p.Kind == "rollback" {
		return true, nil
	} // Healthy in the old binary will finalize.
	r.Status = "rolled_back"
	r.Message = fmt.Sprintf("DumpCat %s did not start (%s) — %s and its database were restored automatically", p.ToVersion, reason, p.FromVersion)
	if err := finishChange(b.dataDir, r); err != nil {
		return false, err
	}
	os.Remove(PreviousExe(b.dataDir))
	return true, nil
}

func applyRecovery(dir string, p *Pending) error {
	mark := func() error {
		if p.Restoring {
			return nil
		}
		p.Restoring = true
		if err := SavePending(dir, p); err != nil {
			p.Restoring = false
			return fmt.Errorf("recording rollback intent: %w", err)
		}
		return nil
	}
	if p.Kind == "update" {
		if err := mark(); err != nil {
			return err
		}
	}
	want := p.FromVersion
	if p.Kind == "rollback" {
		want = p.ToVersion
	}
	if PreviousVersion(dir) != want {
		return errors.New("missing or mismatched previous binary")
	}
	for _, path := range []string{PreviousExe(dir), p.Snapshot} {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("invalid recovery file %s", path)
		}
	}
	if err := copyFile(PreviousExe(dir), p.NewExe, 0755); err != nil {
		return fmt.Errorf("staging previous binary: %w", err)
	}
	if err := restoreWithIntent(p.DBPath, p.Snapshot, mark); err != nil {
		return fmt.Errorf("restoring database: %w", err)
	}
	if err := ReplaceBinary(p.Exe, p.NewExe); err != nil {
		return fmt.Errorf("replacing executable: %w", err)
	}
	// A forced reinstall has no version change to distinguish a restarted
	// previous binary from an interrupted manual rollback. Repeat recovery
	// until we have persisted completion of both replacements.
	if p.Kind == "rollback" && p.FromVersion == p.ToVersion {
		p.Restoring = false
		if err := SavePending(dir, p); err != nil {
			return fmt.Errorf("recording rollback completion: %w", err)
		}
	}
	return nil
}
