package engine

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"dumpcat/internal/pipeline"
)

// Exercise the logical restore path through a real OS pipe. Replace the SQL
// client with a checksum reader so no database or credentials are required.
func BenchmarkPortablePipe(b *testing.B) {
	for _, width := range []int{1, 1024} {
		b.Run(fmt.Sprintf("rowsPerStatement=%d", width), func(b *testing.B) {
			row := "(1847,'item','utf8mb4_0900_ai_ci')"
			line := "INSERT INTO orders VALUES " + row + strings.Repeat(","+row, width-1) + ";\n"
			body := bytes.Repeat([]byte(line), (1<<17)/width)
			raw := append([]byte("CREATE TABLE orders (id INT, name TEXT, note TEXT) COLLATE=utf8mb4_0900_ai_ci;\n"), body...)
			const prelude = "SET SESSION foreign_key_checks=0;\nSET SESSION unique_checks=0;\n"
			expect := sha256.New()
			io.WriteString(expect, prelude+"CREATE TABLE orders (id INT, name TEXT, note TEXT) COLLATE=utf8mb4_unicode_ci;\n")
			expect.Write(body)
			var compressed bytes.Buffer
			wc, err := pipeline.NewWriteChain(&compressed, pipeline.ChainOptions{Compression: "zstd", Threads: 1})
			if err != nil {
				b.Fatal(err)
			}
			if _, err = wc.Write(raw); err != nil {
				b.Fatal(err)
			}
			if err = wc.Close(); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.SetBytes(int64(len(raw)))
			for b.Loop() {
				src := pipeline.NewHashingReader(bytes.NewReader(compressed.Bytes()), nil)
				rd, cleanup, err := pipeline.NewReader(src, "zstd", false, "")
				if err != nil {
					b.Fatal(err)
				}
				portable := PortableSQL(rd, PortableOpts{ConvertCollations: true, StripDefiner: true, SkipGTIDPurged: true})
				in := io.MultiReader(strings.NewReader(prelude), stripSandbox(portable))
				r, w, err := os.Pipe()
				if err != nil {
					b.Fatal(err)
				}
				h := sha256.New()
				done := make(chan error, 1)
				go func() { _, err := io.Copy(h, r); r.Close(); done <- err }()
				_, err = io.Copy(w, in)
				closeErr := w.Close()
				readErr := <-done
				cleanup()
				if err != nil || closeErr != nil || readErr != nil {
					b.Fatalf("pipe: %v %v %v", err, closeErr, readErr)
				}
				if !bytes.Equal(h.Sum(nil), expect.Sum(nil)) || src.SHA256() != wc.SHA256() {
					b.Fatal("data changed")
				}
			}
		})
	}
}

type portableChunk struct {
	data  []byte
	calls int
}

func (r *portableChunk) Read(buf []byte) (int, error) {
	r.calls++
	if r.calls == 1 {
		return copy(buf, r.data), nil
	}
	return 0, io.ErrUnexpectedEOF
}

func TestPortableReadBoundaries(t *testing.T) {
	const one = "INSERT INTO t VALUES (1);\n"
	const two = "REPLACE INTO t VALUES (2);\n"
	const partial = "INSERT INTO t VALUES (3)"
	source := &portableChunk{data: []byte(one + "SET @@SESSION.SQL_LOG_BIN=0;\n" + two + partial)}
	r := PortableSQL(source, PortableOpts{SkipGTIDPurged: true})
	buf := make([]byte, 4096)
	n, err := r.Read(buf)
	if err != nil || string(buf[:n]) != one+two || source.calls != 1 {
		t.Fatalf("first batch %q, err %v, reads %d", buf[:n], err, source.calls)
	}
	rest, err := io.ReadAll(r)
	if err != io.ErrUnexpectedEOF || string(rest) != partial {
		t.Fatalf("partial %q err %v", rest, err)
	}
}

func TestPortableOutputChunks(t *testing.T) {
	input := "SET @@GLOBAL.GTID_PURGED='a:1,\nb:2';\nINSERT INTO t VALUES ('utf8mb4_0900_ai_ci');\nCREATE TABLE t COLLATE=utf8mb4_0900_ai_ci;\nREPLACE INTO t VALUES (2);"
	want := "-- SET @@GLOBAL.GTID_PURGED skipped by DumpCat\nINSERT INTO t VALUES ('utf8mb4_0900_ai_ci');\nCREATE TABLE t COLLATE=utf8mb4_unicode_ci;\nREPLACE INTO t VALUES (2);"
	for _, size := range []int{1, 7, 65, 65536} {
		r := PortableSQL(strings.NewReader(input), PortableOpts{SkipGTIDPurged: true, ConvertCollations: true})
		var got bytes.Buffer
		if _, err := io.CopyBuffer(struct{ io.Writer }{&got}, r, make([]byte, size)); err != nil || got.String() != want {
			t.Fatalf("size %d: got %q err %v", size, got.String(), err)
		}
	}
}

type portableShortWriter struct{}

func (portableShortWriter) Write(p []byte) (int, error) { return len(p) - 1, nil }

func TestPortableWriteErrors(t *testing.T) {
	stream := func() io.Reader {
		return PortableSQL(strings.NewReader(strings.Repeat("INSERT INTO t VALUES (1);\n", 4096)), PortableOpts{ConvertCollations: true})
	}
	if _, err := io.Copy(portableShortWriter{}, stream()); err != io.ErrShortWrite {
		t.Fatalf("short write: %v", err)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(w, stream()); err == nil {
		t.Fatal("closed client pipe accepted data")
	}
}
