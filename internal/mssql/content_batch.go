package mssql

import (
	"context"
	"database/sql"
	"fmt"
	"hash"
	"strings"
)

// contentBatch accepts only server-discovered, QuoteName-escaped table
// references. Consume exactly one result per table, in fingerprint order.
func contentBatch(ctx context.Context, db *sql.DB, tables []string, digest hash.Hash) error {
	rows, err := db.QueryContext(ctx, "SELECT * FROM "+strings.Join(tables, "; SELECT * FROM "))
	if err != nil {
		return err
	}
	defer rows.Close()
	for i, t := range tables {
		if i > 0 && !rows.NextResultSet() {
			if err := rows.Err(); err != nil {
				return err
			}
			return fmt.Errorf("missing result for %s", t)
		}
		if err := tableContent(rows, t, digest); err != nil {
			return fmt.Errorf("%s: %w", t, err)
		}
	}
	if rows.NextResultSet() {
		return fmt.Errorf("unexpected extra result while comparing tables")
	}
	return rows.Err()
}
