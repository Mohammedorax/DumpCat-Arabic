package folderpack

import (
	"archive/zip"
	"compress/flate"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"filippo.io/age"
)

func copyStream(ctx context.Context, w io.Writer, r io.Reader, size int64, p *progress) error {
	// Keep one byte to detect overlong small entries.
	return copyStreamBuffer(ctx, w, r, size, p, make([]byte, min(max(size, 0), 65535)+1))
}

func copyStreamBuffer(ctx context.Context, w io.Writer, r io.Reader, size int64, p *progress, buf []byte) error {
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, err := r.Read(buf)
		size -= int64(n)
		if size < 0 {
			return errors.New("حجم أكبر من المتوقع")
		}
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				return err
			}
			if p != nil {
				p.advance(int64(n))
			}
		}
		if err == io.EOF {
			if size != 0 {
				return io.ErrUnexpectedEOF
			}
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func archive(ctx context.Context, o Options, files []entry, p *progress, file string) error {
	if o.Format == "7z" {
		return seven(ctx, o, files, p, file)
	}
	return atomicFile(file, func(out *os.File) error {
		z := zip.NewWriter(out)
		// CreateHeader closes the preceding member. Reset only within this
		// sequential archive, never across jobs or compression levels.
		var compressor *flate.Writer
		z.RegisterCompressor(zip.Deflate, func(w io.Writer) (io.WriteCloser, error) {
			if compressor != nil {
				compressor.Reset(w)
				return compressor, nil
			}
			var err error
			compressor, err = flate.NewWriter(w, min(9, max(1, o.Level)))
			return compressor, err
		})
		var buf [65536]byte
		for _, e := range files {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			h := &zip.FileHeader{Name: e.Name, Method: zip.Deflate, Modified: e.Modified}
			if e.Dir {
				h.Name += "/"
				h.Method = zip.Store
			}
			if storedExtension(e.Name) {
				h.Method = zip.Store
			}
			w, err := z.CreateHeader(h)
			if err != nil {
				return err
			}
			if !e.Dir {
				if err = e.read(func(f *os.File) error { return copyStreamBuffer(ctx, w, f, e.Size, p, buf[:]) }); err != nil {
					return err
				}
			}
		}
		if err := z.Close(); err != nil {
			return err
		}
		stat, err := out.Stat()
		if err != nil {
			return err
		}
		zr, err := zip.NewReader(out, stat.Size())
		if err != nil {
			return err
		}
		for _, item := range zr.File {
			r, err := item.Open()
			if err != nil {
				return err
			}
			err = copyStreamBuffer(ctx, io.Discard, r, int64(item.UncompressedSize64), nil, buf[:])
			r.Close()
			if err != nil {
				return err
			}
		}
		return nil
	})
}

func contents(ctx context.Context, file, password string) ([]entry, *age.X25519Identity, error) {
	return contentsWithZIP(ctx, file, password, nil)
}

// Restore passes its open ZIP so validation and extraction use the same directory.
func contentsWithZIP(ctx context.Context, file, password string, z *zip.ReadCloser) ([]entry, *age.X25519Identity, error) {
	var files []entry
	switch filepath.Ext(file) {
	case ".vol":
		joined, release, err := joinVolumes(ctx, file, os.TempDir())
		if err != nil {
			return nil, nil, err
		}
		defer release()
		return contents(ctx, joined, password)
	case ".dcsnap":
		return decode(file, password)
	case ".zip":
		if z == nil {
			var err error
			z, err = zip.OpenReader(file)
			if err != nil {
				return nil, nil, err
			}
			defer z.Close()
		}
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		files = make([]entry, 0, len(z.File))
		for _, item := range z.File {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			name := strings.TrimSuffix(item.Name, "/")
			if !validName(name) || item.Mode()&os.ModeSymlink != 0 {
				return nil, nil, errors.New("اسم عنصر غير صالح")
			}
			files = append(files, entry{Name: name, Dir: item.FileInfo().IsDir(), Modified: item.Modified, Size: int64(item.UncompressedSize64)})
		}
	case ".7z":
		cmd, err := sevenCommand(ctx, "l", "-slt", "-ba", "-sccUTF-8", "--", file)
		if err != nil {
			return nil, nil, err
		}
		data, err := cmd.Output()
		if err != nil {
			return nil, nil, err
		}
		lines := strings.TrimSpace(strings.ReplaceAll(string(data), "\r", ""))
		for _, part := range strings.Split(lines, "\n\n") {
			var e entry
			for _, line := range strings.Split(part, "\n") {
				k, v, _ := strings.Cut(line, " = ")
				switch k {
				case "Path":
					e.Name = filepath.ToSlash(v)
				case "Size":
					e.Size, err = strconv.ParseInt(v, 10, 64)
					if err != nil {
						return nil, nil, err
					}
				case "CRC":
					e.crc = v
				case "Attributes":
					e.Dir = strings.HasPrefix(v, "D")
				case "Symbolic Link", "Hard Link":
					return nil, nil, errors.New("روابط غير مسموحة")
				}
			}
			if !validName(e.Name) {
				return nil, nil, errors.New("اسم عنصر غير صالح")
			}
			files = append(files, e)
		}
	default:
		return nil, nil, errors.New("صيغة غير مدعومة")
	}
	if len(files) == 0 {
		return nil, nil, errors.New("أرشيف فارغ")
	}
	return files, nil, nil
}

// Avoid PATH lookup in a user-controlled working directory.
func sevenCommand(ctx context.Context, args ...string) (*exec.Cmd, error) {
	var candidates []string
	if exe, err := os.Executable(); err == nil && filepath.Ext(exe) == ".exe" {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "7za.exe"))
	}
	for _, p := range append(candidates, `C:\Program Files\7-Zip\7z.exe`, `C:\Program Files (x86)\7-Zip\7z.exe`, "/usr/bin/7zz", "/usr/bin/7z") {
		if !filepath.IsAbs(p) {
			continue
		}
		if f, err := os.Stat(p); err == nil && f.Mode().IsRegular() {
			cmd := exec.CommandContext(ctx, p, args...)
			prepareCommand(cmd)
			return cmd, nil
		}
	}
	return nil, errors.New("لم يُعثر على 7-Zip. ثبّته أو اختر Zstandard")
}

// Staging gives disjoint source roots safe names and avoids passing wildcard
// or user-controlled source arguments to the command-line archiver.
func seven(ctx context.Context, o Options, files []entry, p *progress, file string) error {
	temp, err := os.MkdirTemp(o.Dest, ".dc-stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	archive := filepath.Join(temp, "archive.7z")
	cmd, err := sevenCommand(ctx, "a", "-t7z", fmt.Sprintf("-mx=%d", max(1, min(9, o.Level))), fmt.Sprintf("-mmt=%d", o.Threads), "-y", "--", archive, "*")
	if err != nil {
		return err
	}
	cmd.Dir = filepath.Join(temp, "payload")
	if err = os.Mkdir(cmd.Dir, 0700); err != nil {
		return err
	}
	for _, e := range files {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		name := filepath.Join(cmd.Dir, filepath.FromSlash(e.Name))
		if e.Dir {
			if err = os.Mkdir(name, 0700); err != nil {
				return err
			}
			continue
		}
		if err = e.read(func(src *os.File) error {
			target, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			if err = copyStream(ctx, target, src, e.Size, p); err != nil {
				target.Close()
				return err
			}
			if err = target.Close(); err != nil {
				return err
			}
			return os.Chtimes(name, e.Modified, e.Modified)
		}); err != nil {
			return err
		}
	}
	if err = cmd.Run(); err != nil {
		return err
	}
	check, err := sevenCommand(ctx, "t", "--", archive)
	if err != nil {
		return err
	}
	if err = check.Run(); err != nil {
		return err
	}
	return os.Rename(archive, file)
}

// Extraction uses only stdout. DumpCat chooses every output path inside os.Root.
func restoreSeven(ctx context.Context, file string, e entry, w io.Writer) error {
	cmd, err := sevenCommand(ctx, "x", "-so", "-spd", "-y", "--", file, filepath.FromSlash(e.Name))
	if err != nil {
		return err
	}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	err = copyStream(ctx, w, pipe, e.Size, nil)
	pipe.Close()
	if done := cmd.Wait(); err == nil {
		err = done
	}
	return err
}
