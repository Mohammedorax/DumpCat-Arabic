package folderpack

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}

func TestFolderPackRoundTrip(t *testing.T) {
	for _, format := range []string{"zstd", "encrypted", "zip", "7z"} {
		t.Run(format, func(t *testing.T) {
			ctx := context.Background()
			if format == "7z" {
				if _, err := sevenCommand(ctx); err != nil {
					t.Skip("7zip optional")
				}
			}
			root := t.TempDir()
			src := filepath.Join(root, "a", "source")
			src2 := filepath.Join(root, "b", "source")
			for _, dir := range []string{src, src2, filepath.Join(src, "obj"), filepath.Join(src, "empty")} {
				must(t, os.MkdirAll(dir, 0700))
			}
			name := "عربي-تجربة.txt"
			buf := bytes.Repeat([]byte("SQL\n\x00"), 1+blockSize/5)
			must(t, os.WriteFile(filepath.Join(src, name), buf, 0600))
			must(t, os.WriteFile(filepath.Join(src2, "empty.txt"), nil, 0600))
			must(t, os.WriteFile(filepath.Join(src, "obj", "cache"), buf, 0600))
			var last int64
			o := Options{Sources: []string{src, src2}, Dest: filepath.Join(root, "backups"), Format: format, Exclude: []string{"obj"}, Threads: 3, Progress: func(done, total int64) {
				if done > total || done < last {
					t.Fatal("progress")
				}
				last = done
			}}
			if format == "encrypted" {
				o.Format = "zstd"
				o.Password = "integration test password"
			}
			result, err := Backup(ctx, o)
			must(t, err)
			if last != int64(len(buf)) {
				t.Fatal(last)
			}
			files, err := Files(result)
			must(t, err)
			if files[len(files)-1] != result {
				t.Fatal(files)
			}
			if format == "encrypted" {
				if _, err := List(result, "wrong"); err == nil {
					t.Fatal("wrong password allowed")
				}
				b, err := os.ReadFile(result)
				must(t, err)
				if bytes.Contains(b, []byte(name)) {
					t.Fatal("name visible")
				}
			}
			listing, err := List(result, o.Password)
			must(t, err)
			full := "source/" + name
			if !slices.Contains(listing, full) || !slices.Contains(listing, "source-2/empty.txt") || slices.Contains(listing, "source/obj/cache") {
				t.Fatal(listing)
			}
			target := filepath.Join(root, "restored")
			must(t, Restore(ctx, result, target, o.Password, nil))
			if err = Restore(ctx, result, target, o.Password, nil); err == nil {
				t.Fatal("existing destination replaced")
			}
			restored, err := os.ReadFile(filepath.Join(target, "source", name))
			must(t, err)
			if !bytes.Equal(buf, restored) {
				t.Fatal("restored data differs")
			}
			if st, err := os.Stat(filepath.Join(target, "source", "empty")); err != nil || !st.IsDir() {
				t.Fatal("empty folder not preserved")
			}
			single := filepath.Join(root, "one")
			must(t, Restore(ctx, result, single, o.Password, []string{full}))
			if _, err = os.Stat(filepath.Join(single, "source-2")); !os.IsNotExist(err) {
				t.Fatal("unselected file appeared")
			}
		})
	}
}

func TestFolderPackIncremental(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	src := filepath.Join(root, "db")
	data := bytes.Repeat([]byte("x"), blockSize+42)
	must(t, os.WriteFile(src, data, 0600))
	o := Options{Sources: []string{src}, Dest: filepath.Join(root, "archive"), Threads: 2}
	one, err := Backup(ctx, o)
	must(t, err)
	orig, err := Files(one)
	must(t, err)
	data[0]++
	must(t, os.WriteFile(src, data, 0600))
	two, err := Backup(ctx, o)
	must(t, err)
	current, err := Files(two)
	must(t, err)
	reused := 0
	for _, obj := range orig {
		if slices.Contains(current, obj) {
			reused++
		}
	}
	if reused != 1 {
		t.Fatalf("reused %d blocks", reused)
	}
	must(t, Prune(o.Dest, 1))
	if _, err = os.Stat(one); !os.IsNotExist(err) {
		t.Fatal("retention failed")
	}
	must(t, Restore(ctx, two, filepath.Join(root, "good"), "", nil))
	must(t, os.WriteFile(current[0], []byte("bad"), 0600))
	dest := filepath.Join(root, "bad")
	if Restore(ctx, two, dest, "", nil) == nil {
		t.Fatal("corruption missed")
	}
	if _, err = os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("partial restore committed")
	}
}

func TestFolderPackSafety(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	src := filepath.Join(root, "src")
	must(t, os.Mkdir(src, 0700))
	if _, err := Backup(ctx, Options{Sources: []string{src}, Dest: filepath.Join(src, "archive")}); err == nil {
		t.Fatal("overlap")
	}
	if err := os.Symlink(root, filepath.Join(src, "link")); err == nil {
		if _, err = Backup(ctx, Options{Sources: []string{src}, Dest: filepath.Join(root, "archive")}); err == nil {
			t.Fatal("link")
		}
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := Backup(canceled, Options{Sources: []string{src}, Dest: filepath.Join(root, "archive")}); err == nil {
		t.Fatal("canceled")
	}
	file := filepath.Join(root, "traversal.zip")
	f, err := os.Create(file)
	must(t, err)
	zw := zip.NewWriter(f)
	w, err := zw.Create("../escaped")
	must(t, err)
	_, err = io.WriteString(w, "bad")
	must(t, err)
	must(t, zw.Close())
	must(t, f.Close())
	if err = Restore(ctx, file, filepath.Join(root, "out"), "", nil); err == nil {
		t.Fatal("traversal")
	}
	if _, err = os.Stat(filepath.Join(root, "escaped")); !os.IsNotExist(err) {
		t.Fatal("escaped")
	}
}
