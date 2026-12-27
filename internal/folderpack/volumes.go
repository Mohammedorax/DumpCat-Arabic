package folderpack

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"dumpcat/internal/sysinfo"
)

// Parts are consecutive bytes of a standard archive. The manifest has no
// filenames, so imported data can never choose a path for restore or pruning.
type volumeIndex struct {
	Format string
	Parts  []volumePart
}
type volumePart struct {
	Bytes int64
	Hash  string
}

const maxParts = 10000

func volumeName(path string, i int) string {
	return fmt.Sprintf("%s.%03d", path, i+1)
}

func splitArchive(ctx context.Context, o Options, files []entry, p *progress, index string) error {
	if o.SplitMB < 1 || o.SplitMB > 4096 {
		return errors.New("حجم الجزء خارج النطاق المسموح")
	}
	work, err := os.MkdirTemp(o.Dest, ".orax-split-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	temp := filepath.Join(work, "data."+o.Format)
	if err = archive(ctx, o, files, p, temp); err != nil {
		return err
	}
	src, err := os.Open(temp)
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return err
	}
	limit := int64(o.SplitMB) << 20
	if info.Size() > maxParts*limit {
		return errors.New("عدد الأجزاء كبير جدًا. اختر حجمًا أكبر للجزء")
	}
	if _, free, e := sysinfo.DiskUsage(o.Dest); e == nil && free >= 0 && free < info.Size() {
		return errors.New("لا تكفي المساحة لتقسيم الأرشيف. حرّر مساحة بحجم النسخة المضغوطة")
	}
	v := volumeIndex{Format: o.Format}
	committed := false
	defer func() {
		if !committed {
			for i := range v.Parts {
				os.Remove(volumeName(index, i))
			}
		}
	}()
	for left := info.Size(); left > 0; {
		n := min(left, limit)
		h := sha256.New()
		err = atomicFile(volumeName(index, len(v.Parts)), func(f *os.File) error {
			return copyStream(ctx, io.MultiWriter(f, h), io.LimitReader(src, n), n, nil)
		})
		if err != nil {
			return err
		}
		v.Parts = append(v.Parts, volumePart{n, hex.EncodeToString(h.Sum(nil))})
		left -= n
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	err = atomicFile(index, func(f *os.File) error { return json.NewEncoder(f).Encode(v) })
	committed = err == nil
	return err
}

// CheckVolumeIndex compares the original split manifest with the hashes
// computed for transport. Size checks alone miss a damaged, equal-size part.
func CheckVolumeIndex(data []byte, sizes []int64, hashes []string) error {
	var v volumeIndex
	if len(data) > 2<<20 || json.Unmarshal(data, &v) != nil ||
		(v.Format != "zip" && v.Format != "7z") || len(v.Parts) == 0 || len(v.Parts) > maxParts ||
		len(sizes) != len(v.Parts) || len(hashes) != len(v.Parts) {
		return errors.New("فهرس الأجزاء لا يطابق قائمة النقل")
	}
	for i, p := range v.Parts {
		if p.Bytes != sizes[i] || p.Hash != hashes[i] {
			return fmt.Errorf("الجزء %d لا يطابق فهرس النسخة الأصلية. أعد التحقق من المصدر", i+1)
		}
	}
	return nil
}

func readVolumes(index string) (volumeIndex, []string, error) {
	var v volumeIndex
	invalid := errors.New("ملف فهرس الأجزاء غير صالح")
	st, err := os.Lstat(index)
	if err != nil || !st.Mode().IsRegular() || st.Size() > 2<<20 || !owned.MatchString(filepath.Base(index)) {
		return v, nil, invalid
	}
	f, err := os.Open(index)
	if err != nil {
		return v, nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 2<<20))
	if err != nil || json.Unmarshal(b, &v) != nil || (v.Format != "zip" && v.Format != "7z") || len(v.Parts) == 0 || len(v.Parts) > maxParts {
		return v, nil, invalid
	}
	names := make([]string, len(v.Parts))
	for i, part := range v.Parts {
		if _, err = hex.DecodeString(part.Hash); err != nil || len(part.Hash) != 64 || part.Bytes <= 0 || part.Bytes > 4096<<20 {
			return v, nil, invalid
		}
		names[i] = volumeName(index, i)
		fi, e := os.Lstat(names[i])
		if e != nil || !fi.Mode().IsRegular() || fi.Size() != part.Bytes {
			return v, nil, fmt.Errorf("الجزء %d مفقود أو حجمه غير صحيح. اجمع الأجزاء في مجلد واحد", i+1)
		}
	}
	return v, names, nil
}

// Reassemble on the restore volume and check every part before extraction.
// No unverified bytes are exposed under the requested restore path.
func joinVolumes(ctx context.Context, index, parent string) (string, func(), error) {
	v, names, err := readVolumes(index)
	if err != nil {
		return "", nil, err
	}
	var size int64
	for _, part := range v.Parts {
		size += part.Bytes
	}
	if _, free, e := sysinfo.DiskUsage(parent); e == nil && free >= 0 && free < size {
		return "", nil, errors.New("لا تكفي المساحة المؤقتة لتجميع الأرشيف")
	}
	dir, err := os.MkdirTemp(parent, ".orax-join-")
	if err != nil {
		return "", nil, err
	}
	remove := func() { os.RemoveAll(dir) }
	target := filepath.Join(dir, "data."+v.Format)
	err = atomicFile(target, func(out *os.File) error {
		for i, part := range v.Parts {
			src, e := os.Open(names[i])
			if e != nil {
				return e
			}
			h := sha256.New()
			e = copyStream(ctx, io.MultiWriter(out, h), src, part.Bytes, nil)
			src.Close()
			if e != nil {
				return e
			}
			if hex.EncodeToString(h.Sum(nil)) != part.Hash {
				return fmt.Errorf("الجزء %d تالف. أعد نقله ثم حاول الاستعادة", i+1)
			}
		}
		return nil
	})
	if err != nil {
		remove()
		return "", nil, err
	}
	return target, remove, nil
}
