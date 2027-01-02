package engine

import (
	"bytes"
	"io"
	"testing"
)

func BenchmarkPortableStream(b *testing.B) {
	for _, tc := range []struct{ name, stmt string }{
		{"schema", "CREATE TABLE orders (id bigint PRIMARY KEY, name varchar(100) NOT NULL) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;\n"},
		{"data", "INSERT INTO orders VALUES(42,'customer');\n"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			data := bytes.Repeat([]byte(tc.stmt), (2<<20)/len(tc.stmt))
			b.SetBytes(int64(len(data)))
			for b.Loop() {
				r := PortableSQL(bytes.NewReader(data), PortableOpts{ConvertCollations: true, StripDefiner: true, SkipGTIDPurged: true})
				if n, err := io.Copy(io.Discard, r); err != nil || n != int64(len(data)) {
					b.Fatal(n, err)
				}
			}
		})
	}
}
