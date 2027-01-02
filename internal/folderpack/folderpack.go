// Package folderpack stores portable folder snapshots. A snapshot is committed
// only after its payloads are durable. Each destination belongs to one job.
package folderpack

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"dumpcat/internal/sysinfo"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Options struct {
	SplitMB                int
	Baseline               string
	Shadow                 bool
	views                  map[string]string
	Sources, Exclude       []string
	Dest, Format, Password string
	Level, Threads         int
	Progress               func(done, total int64)
}
type entry struct {
	Name     string
	Dir      bool  `json:",omitempty"`
	Size     int64 `json:",omitempty"`
	Modified time.Time
	Hash     string  `json:",omitempty"`
	Blocks   []block `json:",omitempty"`
	crc      string
	src      string
	info     fs.FileInfo
}
type progress struct {
	done, total int64
	tick        func(int64, int64)
}

func (p *progress) advance(n int64) {
	p.done += n
	if p.tick != nil {
		p.tick(p.done, p.total)
	}
}

var destinationLocks sync.Map

func lock(dest string) func() {
	m, _ := destinationLocks.LoadOrStore(strings.ToLower(filepath.Clean(dest)), new(sync.Mutex))
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

func validName(name string) bool {
	if !fs.ValidPath(name) || name == "." || !filepath.IsLocal(name) || strings.ContainsAny(name, "\\:\x00\r\n") {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if strings.TrimRight(part, " .") != part {
			return false
		}
	}
	return true
}

func cleanPath(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", errors.New("المسار فارغ")
	}
	p, err := filepath.Abs(raw)
	if err != nil {
		return "", err
	}
	for cur := p; ; cur = filepath.Dir(cur) {
		fi, err := os.Lstat(cur)
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		if err == nil && fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			return "", fmt.Errorf("مسار مرتبط أو غير مدعوم %q", cur)
		}
		if cur == filepath.Dir(cur) {
			break
		}
	}
	return p, nil
}

func contains(base, p string) bool {
	rel, e := filepath.Rel(strings.ToLower(base), strings.ToLower(p))
	return e == nil && (rel == "." || filepath.IsLocal(rel))
}

// Literal rules are exact matches after the same normalization as glob rules.
// Keep escaped patterns in path.Match on systems where backslash is special.
type exclusions struct {
	literal    map[string]bool
	extensions map[string]bool
	globs      []string
}

func prepareExclusions(patterns []string) (exclusions, error) {
	var rules exclusions
	for _, pattern := range patterns {
		pattern = filepath.ToSlash(pattern)
		if _, err := path.Match(pattern, ""); err != nil {
			return exclusions{}, err
		}
		pattern = strings.ToLower(strings.TrimSpace(pattern))
		// A single literal extension glob can only match the final
		// extension of a basename. Keep compound patterns in path.Match.
		if strings.HasPrefix(pattern, "*.") && !strings.ContainsAny(pattern[2:], "./*?[\\") {
			if rules.extensions == nil {
				rules.extensions = make(map[string]bool)
			}
			rules.extensions[pattern[1:]] = true
		} else if strings.ContainsAny(pattern, "*?[\\") {
			rules.globs = append(rules.globs, pattern)
		} else {
			if rules.literal == nil {
				rules.literal = make(map[string]bool)
			}
			rules.literal[pattern] = true
		}
	}
	return rules, nil
}

func (rules exclusions) matches(rel string) bool {
	if len(rules.literal) == 0 && len(rules.globs) == 0 && len(rules.extensions) == 0 {
		return false
	}
	for _, name := range []string{path.Base(rel), rel} {
		name = strings.ToLower(name)
		if rules.literal[name] || (len(rules.extensions) != 0 && rules.extensions[path.Ext(name)]) {
			return true
		}
		for _, pattern := range rules.globs {
			if match, _ := path.Match(pattern, name); match {
				return true
			}
		}
	}
	return false
}

type sourceRoot struct {
	full, dir, name string
	depth           int
}

func describeSource(src string) sourceRoot {
	folded := strings.ToLower(src)
	depth := strings.Count(folded, string(filepath.Separator))
	if filepath.Dir(src) == src {
		depth = -1
	}
	dir, name := filepath.Split(folded)
	return sourceRoot{src, dir, name, depth}
}

func (r sourceRoot) overlaps(other sourceRoot) bool {
	// Distinct clean paths at the same depth cannot contain one another.
	// Preserve the original checks for volume roots and possible aliases.
	if r.depth >= 0 && r.depth == other.depth &&
		(!strings.EqualFold(r.name, other.name) || (r.dir != other.dir && !strings.EqualFold(r.dir, other.dir))) {
		return false
	}
	return contains(r.full, other.full) || contains(other.full, r.full)
}

func scan(ctx context.Context, o Options) ([]entry, int64, error) {
	var files []entry
	var total int64
	used := map[string]bool{}
	var roots []sourceRoot
	nextAlias := map[string]int{}
	rules, err := prepareExclusions(o.Exclude)
	if err != nil {
		return nil, 0, err
	}
	for _, s := range o.Sources {
		src, err := cleanPath(s)
		if err != nil {
			return nil, 0, err
		}
		if contains(src, o.Dest) || contains(o.Dest, src) {
			return nil, 0, errors.New("افصل مجلد النسخ عن المصادر")
		}
		root := describeSource(src)
		for _, base := range roots {
			if root.overlaps(base) {
				return nil, 0, errors.New("مصادر مكررة أو متداخلة")
			}
		}
		roots = append(roots, root)
		base := filepath.Base(src)
		if !validName(base) {
			return nil, 0, fmt.Errorf("اسم المصدر غير صالح %q", base)
		}
		alias := base
		key := strings.ToLower(base)
		for i := max(2, nextAlias[key]); used[strings.ToLower(alias)]; i++ {
			alias = fmt.Sprintf("%s-%d", base, i)
			nextAlias[key] = i + 1
		}
		used[strings.ToLower(alias)] = true
		view := src
		if o.Shadow {
			volume := filepath.VolumeName(src)
			device := o.views[strings.ToUpper(volume)]
			if device == "" {
				return nil, 0, errors.New("لم تتوفر لقطة القرص")
			}
			view = device + src[len(volume):]
		}
		err = filepath.WalkDir(view, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			sub, err := filepath.Rel(view, p)
			if err != nil {
				return err
			}
			rel := path.Join(alias, filepath.ToSlash(sub))
			if sub != "." && (rules.matches(rel) || rules.matches(filepath.ToSlash(sub))) {
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if !validName(rel) {
				return fmt.Errorf("اسم غير صالح %q", rel)
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if (!info.IsDir() && !info.Mode().IsRegular()) || info.Mode()&(os.ModeIrregular|os.ModeSymlink) != 0 {
				return fmt.Errorf("رابط أو ملف خاص %q", p)
			}
			e := entry{Name: rel, Dir: d.IsDir(), Modified: info.ModTime(), src: p, info: info}
			if !e.Dir {
				e.Size = info.Size()
				total += e.Size
			}
			files = append(files, e)
			return nil
		})
		if err != nil {
			return nil, 0, err
		}
	}
	if len(files) == 0 {
		return nil, 0, errors.New("حدّد مصدرًا واحدًا على الأقل")
	}
	return files, total, nil
}

func (e entry) read(fn func(*os.File) error) error {
	f, err := os.Open(e.src)
	if err != nil {
		return err
	}
	defer f.Close()
	check := func() error {
		fi, err := f.Stat()
		if err != nil {
			return err
		}
		if !os.SameFile(e.info, fi) || fi.Size() != e.Size || !fi.ModTime().Equal(e.Modified) {
			return fmt.Errorf("تغير الملف أثناء النسخ %q", e.Name)
		}
		return nil
	}
	if err = check(); err != nil {
		return err
	}
	if err = fn(f); err != nil {
		return err
	}
	return check()
}

func Backup(ctx context.Context, o Options) (result string, err error) {
	o.Dest, err = cleanPath(o.Dest)
	if err != nil {
		return "", err
	}
	defer lock(o.Dest)()
	o.Format = strings.ToLower(o.Format)
	if o.Format == "" || o.Format == "auto" {
		o.Format = "zstd"
	}
	o.Threads = min(6, max(1, o.Threads))
	if o.Format != "zstd" && o.Password != "" {
		return "", errors.New("التشفير متاح لتنسيق Zstandard")
	}
	if o.Shadow {
		o.views = map[string]string{}
		for _, source := range o.Sources {
			src, e := cleanPath(source)
			if e != nil {
				return "", e
			}
			volume := strings.ToUpper(filepath.VolumeName(src))
			if o.views[volume] != "" {
				continue
			}
			device, closeView, e := openShadow(ctx, volume)
			if e != nil {
				return "", e
			}
			defer func() {
				if e := closeView(); e != nil {
					err = errors.Join(err, fmt.Errorf("تعذر تحرير لقطة VSS للقرص %s: %w", volume, e))
				}
			}()
			o.views[volume] = device
		}
	}
	files, total, err := scan(ctx, o)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(o.Dest, 0700); err != nil {
		return "", err
	}
	var guard checkedSnapshot
	if err = preflight(ctx, &o, files, total, &guard); err != nil {
		return "", err
	}
	var id [8]byte
	if _, err = rand.Read(id[:]); err != nil {
		return "", err
	}
	name := filepath.Join(o.Dest, "dc-"+time.Now().UTC().Format("20060102T150405.000000000Z")+"-"+hex.EncodeToString(id[:]))
	progress := &progress{total: total, tick: o.Progress}
	progress.advance(0)
	switch o.Format {
	case "zstd":
		name += ".dcsnap"
		err = backupSnapshot(ctx, o, files, progress, name, &guard)
	case "zip", "7z":
		if o.SplitMB != 0 {
			name += ".vol"
			err = splitArchive(ctx, o, files, progress, name)
		} else {
			name += "." + o.Format
			err = archive(ctx, o, files, progress, name)
		}
	default:
		return "", errors.New("صيغة غير مدعومة")
	}
	if err != nil {
		return "", err
	}
	return name, nil
}

func atomicFile(target string, write func(*os.File) error) error {
	f, err := os.CreateTemp(filepath.Dir(target), ".dc-part-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = write(f)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if _, err = os.Lstat(target); !os.IsNotExist(err) {
		return fmt.Errorf("الهدف موجود أو غير متاح %q", target)
	}
	return os.Rename(f.Name(), target)
}

func List(file, password string) ([]string, error) {
	a, err := cleanPath(file)
	if err != nil {
		return nil, err
	}
	parts, _, err := contents(context.Background(), a, password)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range parts {
		names = append(names, e.Name)
	}
	return names, nil
}

// Restore selections use exact, case-sensitive archive names. A selected
// directory also includes descendants at slash boundaries.
type restoreSelection struct {
	names    map[string]bool
	longest  int
	prefixes []string
}

// Compare as though each path ended in a slash, without copying long names.
// In that order "a-" comes before "a", rather than separating "a" from "a/b".
func compareSelectionPath(a, b string) int {
	n := min(len(a), len(b))
	if c := strings.Compare(a[:n], b[:n]); c != 0 {
		return c
	}
	if len(a) > n && a[n] != '/' {
		return int(a[n]) - int('/')
	}
	if len(b) > n && b[n] != '/' {
		return int('/') - int(b[n])
	}
	return len(a) - len(b)
}

func belowSelection(name, parent string) bool {
	return len(name) > len(parent) && name[len(parent)] == '/' && strings.HasPrefix(name, parent)
}

func newRestoreSelection(selected []string) restoreSelection {
	s := restoreSelection{names: make(map[string]bool, len(selected))}
	for _, name := range selected {
		s.names[name] = false
		s.longest = max(s.longest, len(name))
	}
	// A dense set of requested lengths can still cause quadratic hashing.
	// For long paths, sort complete slash-terminated prefixes and remove
	// descendants. The remaining prefixes describe disjoint ranges.
	if s.longest > 256 {
		prefixes := make([]string, 0, len(s.names))
		for name := range s.names {
			prefixes = append(prefixes, name)
		}
		slices.SortFunc(prefixes, compareSelectionPath)
		s.prefixes = prefixes[:0]
		for _, prefix := range prefixes {
			if n := len(s.prefixes); n == 0 || !belowSelection(prefix, s.prefixes[n-1]) {
				s.prefixes = append(s.prefixes, prefix)
			}
		}
		clear(prefixes[len(s.prefixes):])
	}
	return s
}

func (s restoreSelection) includes(name string) bool {
	if len(s.names) == 0 || (len(name) <= s.longest && s.names[name]) {
		return true
	}
	if len(s.prefixes) > 0 {
		// Only the closest preceding range can contain name.
		i, found := slices.BinarySearchFunc(s.prefixes, name, compareSelectionPath)
		return !found && i > 0 && belowSelection(name, s.prefixes[i-1])
	}
	// No longer prefix can match. Avoid repeatedly hashing long paths
	// from deeply nested unselected entries.
	for i := 0; i < len(name) && i <= s.longest; i++ {
		if name[i] == '/' && s.names[name[:i]] {
			return true
		}
	}
	return false
}

// Restore never merges or overwrites an existing destination.
func Restore(ctx context.Context, file, dest, password string, selected []string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	err := restoreFolder(ctx, file, dest, password, selected, true)
	if errors.Is(err, errSevenOrder) && ctx.Err() == nil {
		return restoreFolder(ctx, file, dest, password, selected, false)
	}
	return err
}

func restoreFolder(ctx context.Context, file, dest, password string, selected []string, batch bool) error {
	file, err := cleanPath(file)
	if err != nil {
		return err
	}
	dest, err = cleanPath(dest)
	if err != nil {
		return err
	}
	if _, err = os.Lstat(dest); !os.IsNotExist(err) {
		return errors.New("اختر مجلد استعادة جديدًا")
	}
	if filepath.Ext(file) == ".vol" {
		parent := filepath.Dir(dest)
		if err = os.MkdirAll(parent, 0700); err != nil {
			return err
		}
		joined, release, err := joinVolumes(ctx, file, parent)
		if err != nil {
			return err
		}
		defer release()
		file = joined
	}
	var z *zip.ReadCloser
	if filepath.Ext(file) == ".zip" {
		z, err = zip.OpenReader(file)
		if err != nil {
			return err
		}
		defer z.Close()
	}
	entries, identity, err := contentsWithZIP(ctx, file, password, z)
	if err != nil {
		return err
	}
	selection := newRestoreSelection(selected)
	seen := make(map[string]bool, len(entries))
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		k := strings.ToLower(e.Name)
		if !validName(e.Name) || seen[k] || e.Size < 0 {
			return fmt.Errorf("مسار أرشيف مرفوض %q", e.Name)
		}
		seen[k] = true
		if _, requested := selection.names[e.Name]; requested {
			selection.names[e.Name] = true
		}
	}
	for _, sel := range selected {
		if !selection.names[sel] {
			return fmt.Errorf("عنصر مفقود %q", sel)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	parent := filepath.Dir(dest)
	if err = os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	var sizes []int64
	for _, item := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !item.Dir && selection.includes(item.Name) {
			sizes = append(sizes, item.Size)
		}
	}
	if err = sysinfo.CheckSpace(parent, sizes...); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	var stream *sevenStream
	if batch && filepath.Ext(file) == ".7z" && len(selected) == 0 && len(sizes) > 1 {
		stream, err = startSevenStream(ctx, file, entries)
		if err != nil {
			return err
		}
		defer stream.close()
	}
	tmp, err := os.MkdirTemp(parent, ".dc-restore-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	root, err := os.OpenRoot(tmp)
	if err != nil {
		return err
	}
	defer root.Close()
	for i, e := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !selection.includes(e.Name) {
			continue
		}
		local := filepath.FromSlash(e.Name)
		if e.Dir {
			if err = root.MkdirAll(local, 0700); err != nil {
				return err
			}
			continue
		}
		if err = root.MkdirAll(filepath.Dir(local), 0700); err != nil {
			return err
		}
		out, err := root.OpenFile(local, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		sum := sha256.New()
		writer := io.MultiWriter(out, sum)
		switch filepath.Ext(file) {
		case ".zip":
			if i >= len(z.File) || z.File[i].Name != e.Name {
				err = errors.New("تغير الأرشيف")
				break
			}
			var r io.ReadCloser
			r, err = z.File[i].Open()
			if err == nil {
				err = copyStream(ctx, writer, r, e.Size, nil)
				r.Close()
			}
		case ".7z":
			if stream != nil {
				err = stream.copy(ctx, e, writer)
			} else {
				err = restoreSeven(ctx, file, e, writer)
			}
		default:
			err = restoreBlocks(ctx, file, e, identity, writer)
		}
		if err == nil && e.Hash != "" && hex.EncodeToString(sum.Sum(nil)) != e.Hash {
			err = errors.New("بصمة الملف غير متطابقة")
		}
		if err == nil {
			err = out.Sync()
		}
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return fmt.Errorf("%s: %w", e.Name, err)
		}
		if !e.Modified.IsZero() {
			if err = root.Chtimes(local, e.Modified, e.Modified); err != nil {
				return err
			}
		}
	}
	if stream != nil {
		if err = stream.finish(entries); err != nil {
			return err
		}
	}
	if err := root.Close(); err != nil {
		return err
	}
	return finishRestore(ctx, tmp, dest, os.Rename)
}

// Windows can keep a handle open briefly on a freshly extracted file.
// Retry sharing/access errors for at most 775 ms. Never merge with a
// destination created by somebody else during the restore.
func finishRestore(ctx context.Context, tmp, dest string, rename func(string, string) error) error {
	const sharingViolation = syscall.Errno(32)
	for retry := 0; ; retry++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := os.Lstat(dest); err == nil {
			return fmt.Errorf("%s: %w", dest, os.ErrExist)
		} else if !os.IsNotExist(err) {
			return err
		}
		err := rename(tmp, dest)
		if err == nil || runtime.GOOS != "windows" || retry >= 5 || (!errors.Is(err, fs.ErrPermission) && !errors.Is(err, sharingViolation)) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(25 * time.Millisecond << retry):
		}
	}
}

var owned = regexp.MustCompile(`^dc-\d{8}T\d{6}\.\d{9}Z-[0-9a-f]{16}\.(dcsnap|zip|7z|vol)$`)

func snapshots(dest string) ([]string, error) {
	list, err := os.ReadDir(dest)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range list {
		if owned.MatchString(e.Name()) && e.Type().IsRegular() {
			files = append(files, filepath.Join(dest, e.Name()))
		}
	}
	slices.Reverse(files)
	return files, nil
}

// Prune only removes chunks known to be referenced exclusively by expired
// snapshots. Unknown files and unattached data are never deleted.
func Prune(dest string, keep int) error {
	return PruneEligible(dest, keep, nil)
}

// PruneEligible leaves protected and unindexed snapshots in place. They remain
// references when computing which content-addressed chunks are safe to unlink.
func PruneEligible(dest string, keep int, eligible map[string]bool) error {
	if keep <= 0 {
		return nil
	}
	dest, err := cleanPath(dest)
	if err != nil {
		return err
	}
	defer lock(dest)()
	list, err := snapshots(dest)
	if err != nil {
		return err
	}
	if len(list) <= keep {
		return nil
	}
	saved := map[string]bool{}
	drop := map[string]bool{}
	retained := 0
	var expired []string
	var checked map[string]bool
	if eligible != nil && len(eligible) <= keep {
		// Even if every eligible archive exists, none can leave the keep window.
		checked = saved
	}
	for _, name := range list {
		files, err := snapshotFiles(name, checked)
		if err != nil {
			return err
		}
		expire := false
		if eligible == nil || eligible[name] {
			retained++
			expire = retained > keep
			if expire {
				expired = append(expired, name)
			}
		}
		for _, item := range files[:len(files)-1] {
			if !expire {
				saved[item] = true
			} else {
				drop[item] = true
			}
		}
	}
	for _, name := range expired {
		if err = os.Remove(name); err != nil {
			return err
		}
	}
	for name := range drop {
		if !saved[name] {
			if err = os.Remove(name); err != nil && !os.IsNotExist(err) {
				return err
			}
		}
	}
	return nil
}
