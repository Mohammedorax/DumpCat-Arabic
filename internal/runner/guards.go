package runner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"dumpcat/internal/storage"
	"dumpcat/internal/store"
)

// Keep an independently recoverable full on each target, even when the
// newer chain has only been checked elsewhere.
func protectVerifiedFull(chains []*chain, keep map[int64]bool, storageID int64) {
	var fallback int64
	for i, c := range chains {
		if c.full == nil || c.full.Type != store.TypeFull {
			continue
		}
		l := hasOKLocation(c.full, storageID)
		if i > 0 && fallback == 0 && c.full.Status == store.StatusSuccess && c.full.VerifyStatus != "failed" && l != nil && l.Verification != "failed" {
			fallback = c.key
		}
		if l != nil && l.Verification == "ok" {
			keep[c.key] = true
			// A partial run may still contain valid bytes, but it cannot
			// displace the previous completely successful chain.
			if c.full.Status != store.StatusPartial && c.full.VerifyStatus != "failed" {
				return
			}
		}
	}
	// Legacy multi-copy backups may have no per-copy proof yet.
	if fallback != 0 {
		keep[fallback] = true
	}
}

// Verify the identity at the current destination. A catalog entry alone
// does not prove a path still belongs to the backup selected for removal.
func matchStoredRun(ctx context.Context, run *store.Run, l *store.RunLocation, b storage.Backend) error {
	data, err := b.ReadFile(ctx, l.Path+"/manifest.json")
	if err != nil {
		return err
	}
	var m store.Manifest
	if json.Unmarshal(data, &m) != nil || m.UUID == "" || m.UUID != run.UUID || !sameFiles(run.Files, m.Files) {
		return errors.New("توقف الحذف لأن فهرس الوجهة لا يطابق النسخة المسجلة")
	}
	return nil
}

// Deletion is recursive and local-source uploads may copy an entire folder.
// A run owns a flat set of files, never sibling data or nested backups.
func checkRunDirectory(ctx context.Context, run *store.Run, l *store.RunLocation, b storage.Backend) error {
	if err := matchStoredRun(ctx, run, l, b); err != nil {
		return err
	}
	entries, err := b.List(ctx, l.Path)
	if err != nil {
		return err
	}
	owned := make(map[string]bool, len(run.Files)+1)
	for _, f := range run.Files {
		owned[f.Name] = true
	}
	owned["manifest.json"] = true
	for _, entry := range entries {
		if entry.IsDir || !owned[entry.Name] {
			return errors.New("توقفت العملية لوجود مجلدات أو ملفات إضافية لا تخص النسخة")
		}
		delete(owned, entry.Name)
	}
	if owned["manifest.json"] {
		return errors.New("تعذّر تأكيد وجود فهرس النسخة في المجلد")
	}
	return nil
}

func (r *Runner) checkLocation(ctx context.Context, run *store.Run, l *store.RunLocation, checkFiles bool) error {
	if l.StorageID == nil {
		return errors.New("وجهة غير مسجلة")
	}
	st, err := r.Store.GetStorage(*l.StorageID)
	if err != nil {
		return err
	}
	b, err := r.Storage.Get(st)
	if err != nil {
		return err
	}
	if !checkFiles {
		return checkRunDirectory(ctx, run, l, b)
	}
	if err = matchStoredRun(ctx, run, l, b); err != nil {
		return err
	}
	if len(run.Files) == 0 {
		return errors.New("لا توجد ملفات للاستعادة")
	}
	if hasSQLBundle(run.Files, run.Meta) {
		if err = verifyBundleManifest(ctx, run, b, l); err != nil {
			return err
		}
	}
	return verifyRemote(ctx, b, l.Path, run.Files)
}

func (r *Runner) hasSurvivingCopy(ctx context.Context, run *store.Run, except int64) bool {
	for _, l := range run.Locations {
		if l.ID != except && l.Status == store.LocOK && l.Verification != "failed" && r.checkLocation(ctx, run, &l, true) == nil {
			return true
		}
	}
	return false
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
