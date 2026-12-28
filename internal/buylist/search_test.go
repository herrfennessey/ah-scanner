package buylist

import (
	"testing"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/listing"
	"github.com/herrfennessey/ah-scanner/internal/store"
)

func TestSearchFindsUnlistedItems(t *testing.T) {
	st := open(t)
	for id, n := range map[int64]string{1: "Rune Thread", 2: "Thread", 3: "Fine Thread", 4: "Threadbare Hood", 5: "Silk 100% Thread"} {
		st.SetItem(ctx, store.Item{ID: id, Name: n})
	}
	at := time.Now().Unix() - 60
	scan(t, st, 113, at, [3]int64{3, 1, 90})
	scan(t, st, 116, at, [3]int64{1, 1, 50}, [3]int64{3, 1, 95})
	if _, err := st.ApplySnapshot(ctx, store.Snapshot{HouseID: 113, Kind: listing.Gear, FetchedAt: at, SHA256: "g"},
		[]listing.Listing{{AuctionID: 9, ItemID: 4, Variant: "of the Bear", Quantity: 1, UnitPrice: 5, Buyout: 5, TimeLeft: listing.Long}}); err != nil {
		t.Fatal(err)
	}
	names := func(q string) (out []string) {
		t.Helper()
		hits, err := Search(ctx, st.DB, houses, q, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range hits {
			out = append(out, h.Name)
		}
		return out
	}
	hits, err := Search(ctx, st.DB, houses, "THREAD", true)
	if err != nil || len(hits) < 4 {
		t.Fatalf("%+v %v", hits, err)
	}
	if hits[0].Name != "Thread" || hits[0].Min != 0 { // exact, though nobody lists it
		t.Errorf("first %+v", hits[0])
	}
	if h := hits[1]; h.Name != "Fine Thread" || h.Min != 90 || h.Where != "horde" {
		t.Errorf("cheapest house: %+v", h)
	}
	if h := hits[2]; h.Name != "Rune Thread" || h.Min != 50 || h.Where != "blackwater" {
		t.Errorf("only on Blackwater: %+v", h)
	}
	for _, h := range hits {
		if h.ID == 4 {
			t.Error("random-suffix gear can't be tracked")
		}
	}
	if got := names("%"); len(got) != 1 || got[0] != "Silk 100% Thread" {
		t.Errorf("%% is a character, not a wildcard: %v", got)
	}
	if got := names("no such thing"); len(got) != 0 {
		t.Errorf("%v", got)
	}
}

// A craft nobody has ever listed isn't in the item table, only in the recipes.
func TestTrackACraftNeverSeen(t *testing.T) {
	st := open(t)
	hits, err := Search(ctx, st.DB, houses, "living crown", true)
	if err != nil || len(hits) != 1 || hits[0].ID != 252561 {
		t.Fatalf("%+v %v", hits, err)
	}
	l, err := New(ctx, st.DB, 252561)
	if err != nil || l.Name != "Living Crown" || len(l.Items) != 7 {
		t.Fatalf("%+v %v", l, err)
	}
}

// Wild Leather gear is only ever listed with random suffixes, but its materials can be collected.
func TestSearchSuffixedCraftOnlyForANewList(t *testing.T) {
	st := open(t)
	st.SetItem(ctx, store.Item{ID: 8211, Name: "Wild Leather Vest"})
	if _, err := st.ApplySnapshot(ctx, store.Snapshot{HouseID: 113, Kind: listing.Gear, FetchedAt: time.Now().Unix() - 60, SHA256: "g"},
		[]listing.Listing{{AuctionID: 9, ItemID: 8211, Variant: "of the Bear", Quantity: 1, UnitPrice: 5, Buyout: 5, TimeLeft: listing.Long}}); err != nil {
		t.Fatal(err)
	}
	if hits, err := Search(ctx, st.DB, houses, "wild leather vest", true); err != nil || len(hits) != 1 || hits[0].ID != 8211 {
		t.Errorf("new list: %+v %v", hits, err)
	}
	if hits, err := Search(ctx, st.DB, houses, "wild leather vest", false); err != nil || len(hits) != 0 {
		t.Errorf("a piece for a list: %+v %v", hits, err)
	}
	if l, err := New(ctx, st.DB, 8211); err != nil || l.Finished != 8211 || len(l.Items) == 0 {
		t.Errorf("materials: %+v %v", l, err)
	}
}
