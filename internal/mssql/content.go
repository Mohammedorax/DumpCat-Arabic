package mssql

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"fmt"
	"hash"
	"sort"
	"strconv"
	"time"

	"dumpcat/internal/store"
)

// Fingerprints are optional observations of the source *after* BACKUP, not
// snapshots. Concurrent writes can explain a mismatch. Never persist row data.
const contentKey = "mssql_content_v1"

// Streaming multiset checksum for unordered tables, including duplicates.
// This is a comparison aid, not an authenticity check. Memory is bounded
// by one scanned row, even when a table lacks a primary key.
type rowSet struct {
	count uint64
	sum   [4]uint64
}

// Preserve one v1 marker per NULL. Hash.Write never modifies its input.
var nullMarkers = bytes.Repeat([]byte{'N'}, 64)

func (s *rowSet) add(h hash.Hash, row []any, scratch *[1024]byte) {
	buf := scratch[:0]
	h.Reset()
	for i := 0; i < len(row); i++ {
		value := row[i]
		// SQL Server integers arrive as int64. Keep the v1 encoding
		// exactly, batching adjacent integers in fixed-size scratch space.
		if n, ok := value.(int64); ok {
			buf = append(buf, "Vint64:"...)
			buf = strconv.AppendInt(buf, n, 10)
			buf = append(buf, ';')
			if cap(buf)-len(buf) < len("Vint64:-9223372036854775808;") {
				h.Write(buf)
				buf = buf[:0]
			}
			continue
		}
		if len(buf) > 0 {
			h.Write(buf)
			buf = buf[:0]
		}
		switch v := value.(type) {

		case nil:
			start := i
			for i+1 < len(row) && i-start+1 < len(nullMarkers) && row[i+1] == nil {
				i++
			}
			h.Write(nullMarkers[:i-start+1])
		case []byte:
			fmt.Fprintf(h, "B%d:", len(v))
			h.Write(v)
		case string:
			fmt.Fprintf(h, "S%d:%s", len(v), v)
		case time.Time:
			// Preserve the v1 timestamp bytes while reusing table-local storage.
			scratch[0] = 'T'
			b := v.AppendFormat(scratch[:1], time.RFC3339Nano)
			h.Write(append(b, ';'))
		default:
			fmt.Fprintf(h, "V%T:%v;", v, v)
		}
	}
	if len(buf) > 0 {
		h.Write(buf)
	}
	var b [32]byte
	h.Sum(b[:0])
	for i := range s.sum {
		s.sum[i] += binary.LittleEndian.Uint64(b[i*8:])
	}
	s.count++
}

func tableContent(rows *sql.Rows, table string, digest hash.Hash) error {
	cols, err := rows.ColumnTypes()
	if err != nil {
		return err
	}
	fmt.Fprintf(digest, "%q %d ", table, len(cols))
	values := make([]any, len(cols))
	dest := make([]any, len(cols))
	for i, col := range cols {
		fmt.Fprintf(digest, "%q %q ", col.Name(), col.DatabaseTypeName())
		dest[i] = &values[i]
	}
	var set rowSet
	var scratch [1024]byte
	h := sha256.New()
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return err
		}
		set.add(h, values, &scratch)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	fmt.Fprintf(digest, "%d %x\n", set.count, set.sum)
	return nil
}

func databaseContent(ctx context.Context, s *store.Server, name string) (string, error) {
	db, err := Open(ctx, s, name)
	if err != nil {
		return "", err
	}
	defer db.Close()
	var permitted int
	if err := db.QueryRowContext(ctx, "SELECT HAS_PERMS_BY_NAME(DB_NAME(), 'DATABASE', 'VIEW DEFINITION')").Scan(&permitted); err != nil {
		return "", err
	}
	if permitted != 1 {
		return "", fmt.Errorf("VIEW DEFINITION required to enumerate user tables")
	}
	rows, err := db.QueryContext(ctx, "SELECT s.name,t.name FROM sys.tables t JOIN sys.schemas s ON s.schema_id=t.schema_id WHERE t.is_ms_shipped=0")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var tables []string
	for rows.Next() {
		var schema, table string
		if err := rows.Scan(&schema, &table); err != nil {
			return "", err
		}
		tables = append(tables, QuoteName(schema)+"."+QuoteName(table))
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	sort.Strings(tables)
	h := sha256.New()
	for len(tables) > 0 {
		// Bound query size and stream each result without buffering rows.
		n := min(len(tables), 32)
		if err := contentBatch(ctx, db, tables[:n], h); err != nil {
			return "", err
		}
		tables = tables[n:]
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// CheckContent runs against the restored database, never the live source.
func CheckContent(ctx context.Context, target *store.Server, run *store.Run, copyDB store.DrillDB) *store.DrillCheck {
	raw, ok := run.Meta[contentKey]
	if !ok {
		return nil
	}
	c := &store.DrillCheck{Kind: "content", Database: copyDB.Name, Name: "مقارنة محتوى الجداول", Status: store.CheckFailed}
	entries, _ := raw.(map[string]any)
	expected, _ := entries[copyDB.Name].(string)
	if len(expected) != 64 {
		c.Message = "تعذّر تسجيل بصمة المحتوى عند النسخ. راجع سجل المهمة وصلاحية قراءة الجداول."
		return c
	}
	actual, err := databaseContent(ctx, target, copyDB.Temp)
	switch {
	case err != nil:
		c.Message = err.Error()
	case actual != expected:
		c.Message = "محتوى الجداول مختلف. تحقق من التعديلات التي حصلت أثناء النسخ أو قراءة البصمة."
	default:
		c.Status = store.CheckOK
		c.Message = "تطابقت بصمة محتوى الجداول المستعادة مع البصمة المسجلة بعد النسخ."
	}
	return c
}
