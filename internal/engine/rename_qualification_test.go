package engine

import (
	"bytes"
	"testing"
)

func TestRenameQualification(t *testing.T) {
	rename := schemaRenamer("shop", "restored")
	for _, tc := range []struct{ line, want string }{
		{"shop", "shop"},
		{"shop orders and shop sales", "shop orders and shop sales"},
		{"(42,'shop order 123')", "(42,'shop order 123')"},
		{"shop.orders", "`restored`.orders"},
		{"`shop`.`orders`", "`restored`.`orders`"},
		{"shop.orders, myshop.items, `shop`.users", "`restored`.orders, myshop.items, `restored`.users"},
		{"shop records with price 1.99", "shop records with price 1.99"},
	} {
		if got := string(rename([]byte(tc.line))); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.line, got, tc.want)
		}
	}
}

func BenchmarkRenameQualification(b *testing.B) {
	rename := schemaRenamer("shop", "shoprestore")
	for _, tc := range []struct{ name, chunk string }{
		{"unqualified", "shop order 245, order quantity: 93, product_id: 982271, payment complete|"},
		{"absent", "transaction 245, order quantity: 93, product_id: 982271, payment complete|"},
		{"references", "CREATE VIEW shop.v AS SELECT * FROM `shop`.`orders`;\n"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			line := bytes.Repeat([]byte(tc.chunk), 256)
			b.SetBytes(int64(len(line)))
			b.ReportAllocs()
			for b.Loop() {
				rename(line)
			}
		})
	}
}
