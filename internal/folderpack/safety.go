package folderpack

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"dumpcat/internal/sysinfo"
)

// Scan metadata already collected by the backup. Never delete the baseline
// or automatically accept a sudden loss as the next baseline.
func checkChange(old, current []entry) error {
	newFiles := make(map[string]entry, len(current))
	for _, f := range current {
		if !f.Dir {
			newFiles[f.Name] = f
		}
	}
	var count, missing, changed int
	for _, f := range old {
		if f.Dir {
			continue
		}
		count++
		v, exists := newFiles[f.Name]
		if !exists {
			missing++
		} else if f.Size != v.Size || (!f.Modified.IsZero() && !v.Modified.IsZero() && f.Modified.Unix()/2 != v.Modified.Unix()/2) {
			changed++
		}
	}
	if count >= 10 && (missing*100 >= count*30 || (missing+changed)*100 >= count*85) {
		return fmt.Errorf("توقّف النسخ لحماية الأرشيف. اختفى %d وتغيّر %d من %d ملفًا. راجع المصدر قبل السماح بالتغييرات من إعدادات المهمة", missing, changed, count)
	}
	return nil
}

func storedExtension(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".7z", ".mp4", ".zip", ".zst", ".gz", ".jpg", ".jpeg", ".png", ".mp3", ".rar", ".webp", ".mkv", ".mov", ".heic", ".avif", ".xz", ".flac":
		return true
	}
	return false
}

func preflight(ctx context.Context, o *Options, files []entry, total int64, guard *checkedSnapshot) error {
	if o.Baseline != "" {
		var old []entry
		var err error
		if o.Format == "zstd" && o.Password != "" && filepath.Ext(o.Baseline) == ".dcsnap" {
			old, _, err = decodeSnapshot(o.Baseline, o.Password, guard)
		} else {
			old, _, err = contents(ctx, o.Baseline, o.Password)
		}
		if err != nil {
			return fmt.Errorf("تعذرت قراءة النسخة المرجعية للتحقق من التغييرات: %w",err)
		}
		if err := checkChange(old, files); err != nil {
			return err
		}
	}
	if o.Level == 0 {
		var compressed int64
		for _, f := range files {
			if storedExtension(f.Name) {
				compressed += f.Size
			}
		}
		o.Level = 3
		if total > 0 && compressed >= total/2 {
			o.Level = 1
		}
	}
	_, free, err := sysinfo.DiskUsage(o.Dest)
	if err != nil || free < 0 { return nil }
	if o.Format == "7z" && total > free {
		return errors.New("مساحة القرص لا تكفي لتجهيز ملفات 7z")
	}
	return nil
}

// TrialRestore uses a separate temporary directory, with the same validation
// and integrity checks as the interactive restore.
func TrialRestore(ctx context.Context, file, password string) error {
	tmp, err := os.MkdirTemp(filepath.Dir(file), ".orax-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	return Restore(ctx, file, filepath.Join(tmp, "restore"), password, nil)
}
