package engine

import (
	"bytes"
	"io"
	"strings"
	"testing"
	"testing/iotest"
)

func TestPortableMariaDBTupleData(t *testing.T) {
	opts := PortableOpts{ConvertCollations: true, StripDefiner: true, SkipGTIDPurged: true, RenameFrom: "shop", RenameTo: "restored"}
	const ddl = "CREATE TABLE shop.t (c TEXT) COLLATE=utf8mb4_0900_ai_ci;\n"
	const converted = "CREATE TABLE `restored`.t (c TEXT) COLLATE=utf8mb4_unicode_ci;\n"
	for _, header := range []string{"INSERT INTO `t` VALUES\r\n", "REPLACE INTO `t` VALUES\n", "INSERT IGNORE INTO `t` (`c`) VALUES \n"} {
		data := header + "('utf8mb4_0900_ai_ci; );'),\r\n" +
			"('DEFINER=`app`@`localhost` shop.orders, ); utf8mb3_general_ci'),\n" +
			"('a\\'b ; SET @@GLOBAL.GTID_PURGED; utf8mb4_uca1400_ai_ci');\r\n"
		src := iotest.OneByteReader(strings.NewReader(ddl + data + ddl))
		got, err := io.ReadAll(PortableSQL(src, opts))
		if err != nil || string(got) != converted+data+converted {
			t.Fatalf("data or DDL changed: %q err=%v", got, err)
		}
	}
}

func TestPortableMariaDBLongTupleAndEOF(t *testing.T) {
	tuple := []byte("INSERT INTO `events` VALUES\n('" + strings.Repeat(`{\"name\":\"utf8mb4_0900_ai_ci\"},`, 4000) + "'),\n('utf8mb4_0900_ai_ci');")
	got, err := io.ReadAll(PortableSQL(bytes.NewReader(tuple), PortableOpts{ConvertCollations: true}))
	if err != nil || !bytes.Equal(got, tuple) {
		t.Fatalf("tuple changed: length=%d err=%v", len(got), err)
	}
}

func TestPortableMariaDBTupleScope(t *testing.T) {
	const ddl = "(c TEXT COLLATE utf8mb4_0900_ai_ci);\n"
	for _, prefix := range []string{"", "INSERT INTO t VALUES (1);\n", "INSERT INTO t VALUES\n(1);\n", "INSERT INTO t VALUES\nCREATE TABLE t\n"} {
		got := portable(t, prefix+ddl, PortableOpts{ConvertCollations: true})
		if got != prefix+"(c TEXT COLLATE utf8mb4_unicode_ci);\n" {
			t.Fatalf("unexpected DDL output: %q", got)
		}
	}
}
