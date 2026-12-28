package orderbook

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/herrfennessey/ah-scanner/internal/store"
)

func TestBooksAt(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	exec := func(q string, args ...any) {
		if _, err := st.DB.ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	// A: 10 units at 5c, open; 3 bought at 4600. B: 4 at 6c, gone at 8200. C: another item.
	exec(`INSERT INTO auction (house_id, kind, auction_id, item_id, variant, unit_price, qty_first, qty_last, first_seen, last_seen, closed_at) VALUES
		(113,'commodity',1,8170,'',5,10,7,1000,4600,NULL),
		(113,'commodity',2,8170,'',6,4,4,1000,4600,8200),
		(113,'commodity',3,4304,'',9,5,5,1000,1000,NULL)`)
	exec(`INSERT INTO sale_event (house_id, kind, auction_id, item_id, variant, ts, outcome, units, unit_price) VALUES
		(113,'commodity',1,8170,'',4600,'partial',3,5)`)
	b, err := LoadBooks(ctx, st.DB, 113, 0, map[int64]bool{8170: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := b.At(4600)[8170], []Level{{5, 7}, {6, 4}}; !reflect.DeepEqual(got, want) {
		t.Errorf("At(4600) = %v, want %v", got, want)
	}
	if got, want := b.At(1000)[8170], []Level{{5, 10}, {6, 4}}; !reflect.DeepEqual(got, want) {
		t.Errorf("At(1000) = %v, want %v (the later sale added back)", got, want)
	}
	if got, want := b.At(8200)[8170], []Level{{5, 7}}; !reflect.DeepEqual(got, want) {
		t.Errorf("At(8200) = %v, want %v", got, want)
	}
	if _, ok := b.At(4600)[4304]; ok {
		t.Error("an item not asked for is in the books")
	}
}

func TestBuyCost(t *testing.T) {
	book := []Level{{100, 5}, {200, 10}}
	if c, ok := BuyCost(book, 8); !ok || c != 1100 {
		t.Fatalf("8 units: %d %v", c, ok)
	}
	if _, ok := BuyCost(book, 20); ok {
		t.Fatal("20 units should not be coverable")
	}
}
