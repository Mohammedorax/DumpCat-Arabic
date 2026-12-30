package folderpack

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// BAK is the expected content of one flat entry, derived before compression.
type BAK struct {
	Size   int64
	SHA256 string
}

// ValidBAKName limits SQL archive members to literal, flat file names.
func ValidBAKName(name string) bool {
	return validName(name) && filepath.Base(name) == name && strings.HasSuffix(name, ".bak") && !strings.ContainsAny(name, "*?")
}

// PackBAKs runs only in the private, per-run staging directory. Non-solid
// 7z permits verifying individual files without decompressing preceding ones.
func PackBAKs(ctx context.Context, dir, dest string, files map[string]BAK, level, workers int) error {
	if len(files) == 0 {
		return errors.New("لا توجد ملفات BAK للأرشفة")
	}
	var entries []entry
	for name, f := range files {
		if !ValidBAKName(name) {
			return errors.New("اسم ملف BAK غير صالح")
		}
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() != f.Size || f.Size <= 0 {
			return fmt.Errorf("تغير حجم %s", name)
		}
		entries = append(entries, entry{Name: name, Size: f.Size, Modified: info.ModTime(), src: path, info: info})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name < entries[j].Name })
	switch filepath.Ext(dest) {
	case ".zip":
		return archive(ctx, Options{Format: "zip", Level: level}, entries, nil, dest)
	case ".7z":
		abs, err := filepath.Abs(dest)
		if err != nil {
			return err
		}
		if _, err = os.Lstat(abs); !os.IsNotExist(err) {
			return errors.New("مسار الأرشيف مستخدم")
		}
		// Supply the exact same file set as ZIP. A UTF-8 list also avoids
		// the Windows command-line limit on jobs with many databases.
		list, err := os.CreateTemp(filepath.Dir(abs), ".sql-files-*.txt")
		if err != nil {
			return err
		}
		defer os.Remove(list.Name())
		var names strings.Builder
		for _, e := range entries {
			names.WriteString(e.Name)
			names.WriteByte('\n')
		}
		_, err = io.WriteString(list, names.String())
		if err = errors.Join(err, list.Close()); err != nil {
			return err
		}
		cmd, err := sevenCommand(ctx, "a", "-t7z", "-ms=off", "-r-", "-scsUTF-8", "-i@"+list.Name(), fmt.Sprintf("-mx=%d", level), fmt.Sprintf("-mmt=%d", max(1, workers)), "-y", "--", abs)
		if err != nil {
			return err
		}
		cmd.Dir = dir
		if err = cmd.Run(); err != nil {
			return fmt.Errorf("تعذر إنشاء أرشيف 7z: %w", err)
		}
		return nil
	}
	return errors.New("صيغة أرشيف غير صالحة")
}

// CheckBAKs rejects missing, duplicate, unexpected, linked or changed files.
// A non-empty output is a new restore directory, never the original database.
func CheckBAKs(ctx context.Context, file string, expected map[string]BAK, output string) (err error) {
	entries, _, err := contents(ctx, file, "")
	if err != nil {
		return err
	}
	if len(entries) != len(expected) || len(entries) == 0 {
		return errors.New("عدد ملفات الأرشيف غير مطابق")
	}
	seen := map[string]bool{}
	for _, e := range entries {
		want, ok := expected[e.Name]
		k := strings.ToLower(e.Name)
		if !ok || !ValidBAKName(e.Name) || e.Dir || seen[k] || e.Size <= 0 || e.Size != want.Size {
			return errors.New("ملف غير مطابق لفهرس النسخة")
		}
		seen[k] = true
	}
	var z *zip.ReadCloser
	if filepath.Ext(file) == ".zip" {
		z, err = zip.OpenReader(file)
		if err != nil {
			return err
		}
		defer z.Close()
		if len(z.File) != len(entries) {
			return errors.New("تغيّر الأرشيف أثناء الفحص")
		}
	}
	var created []string
	if output != "" {
		if err = os.Mkdir(output, 0700); err != nil {
			return err
		}
		// On failure remove only files created by this call. Never remove
		// an existing output directory or a file added by another writer.
		defer func() {
			if err != nil {
				for _, path := range created {
					err = errors.Join(err, os.Remove(path))
				}
				err = errors.Join(err, os.Remove(output))
			}
		}()
	}
	// Non-solid SQL bundles can contain hundreds of small BAKs. Stream the
	// validated archive once instead of starting 7-Zip for every member.
	// No archive-controlled paths are written by 7-Zip. A size, order or
	// content mismatch must fail the per-member hash or the final EOF check.
	var stream io.Reader
	if filepath.Ext(file) == ".7z" && len(entries) > 1 {
		cmd, startErr := sevenCommand(ctx, "x", "-so", "-spd", "-y", "--", file)
		if startErr != nil {
			return startErr
		}
		pipe, startErr := cmd.StdoutPipe()
		if startErr != nil {
			return startErr
		}
		if err = cmd.Start(); err != nil {
			return err
		}
		stream = pipe
		// Run before the output cleanup above. 7-Zip can report an integrity
		// error even after writing all expected bytes.
		defer func() {
			if err == nil {
				err = copyStream(ctx, io.Discard, pipe, 0, nil)
			}
			pipe.Close()
			err = errors.Join(err, cmd.Wait(), ctx.Err())
		}()
	}
	for i, e := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		sum := sha256.New()
		var w io.Writer = sum
		var out *os.File
		if output != "" {
			out, err = os.OpenFile(filepath.Join(output, e.Name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
			if err != nil {
				return err
			}
			created = append(created, out.Name())
			w = io.MultiWriter(sum, out)
		}
		if z != nil {
			var r io.ReadCloser
			r, err = z.File[i].Open()
			if err == nil {
				err = copyStream(ctx, w, r, e.Size, nil)
				r.Close()
			}
		} else if stream != nil {
			err = copyStream(ctx, w, io.LimitReader(stream, e.Size), e.Size, nil)
		} else {
			err = restoreSeven(ctx, file, e, w)
		}
		if out != nil {
			err = errors.Join(err, out.Close())
		}
		if err != nil {
			return err
		}
		if hex.EncodeToString(sum.Sum(nil)) != expected[e.Name].SHA256 {
			return fmt.Errorf("بصمة SHA-256 غير مطابقة للملف %s", e.Name)
		}
	}
	return ctx.Err()
}
