package runner

import (
	"errors"
	"os"
	"path/filepath"

	"dumpcat/internal/store"
)

// Keep an independently recoverable full on each target, even when the
// newer chain has only been checked elsewhere.
func protectVerifiedFull(chains []*chain, keep map[int64]bool, storageID int64) {
	for _, c := range chains {
		if c.full == nil || c.full.Type != store.TypeFull {
			continue
		}
		l := hasOKLocation(c.full, storageID)
		if l != nil && l.Verification == "ok" {
			keep[c.key] = true
			// A partial run may still contain valid bytes, but it cannot
			// displace the previous completely successful chain.
			if c.full.Status != store.StatusPartial && c.full.VerifyStatus != "failed" {
				return
			}
		}
	}
}
func remainingCopies(run *store.Run, except int64) int {
	n := 0
	for _, l := range run.Locations {
		if l.ID != except && l.Status == store.LocOK && l.StorageID != nil && l.Verification != "failed" {
			n++
		}
	}
	return n
}

// Fail closed on a shared directory, including Windows aliases and junctions.
// This also protects copies registered by older versions.
func (r *Runner) distinctLocation(run *store.Run, loc *store.RunLocation) error {
	if loc.StorageID == nil || loc.StorageType != "local" {
		return nil
	}
	st, err := r.Store.GetStorage(*loc.StorageID)
	if err != nil {
		return err
	}
	b, err := r.Storage.Get(st)
	if err != nil {
		return err
	}
	dst := b.LocalPath(loc.Path)
	info, err := os.Stat(dst)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, other := range run.Locations {
		if other.ID == loc.ID || other.StorageID == nil || other.StorageType != "local" || other.Status != store.LocOK {
			continue
		}
		s, err := r.Store.GetStorage(*other.StorageID)
		if err != nil {
			return err
		}
		ob, err := r.Storage.Get(s)
		if err != nil {
			return err
		}
		src := ob.LocalPath(other.Path)
		from, err := os.Stat(src)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if filepath.Clean(src) == filepath.Clean(dst) || os.SameFile(info, from) {
			return errors.New("تشير الوجهتان إلى المجلد نفسه. أوقفنا الحذف حفاظًا على النسخة")
		}
	}
	return nil
}
