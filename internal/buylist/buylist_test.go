package buylist

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/listing"
	"github.com/herrfennessey/ah-scanner/internal/store"
)

var (
	ctx    = context.Background()
	houses = []House{{113, "horde", 0.05}, {116, "blackwater", 0.15}}
)

func open(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// scan stores one hourly scan: lots of {item, units, price}.
func scan(t *testing.T, st *store.Store, house, at int64, lots ...[3]int64) {
	t.Helper()
	var l []listing.Listing
	for i, x := range lots {
		l = append(l, listing.Listing{AuctionID: at + house*1e6 + int64(i), ItemID: x[0], Quantity: x[1], UnitPrice: x[2], TimeLeft: listing.Long})
	}
	if _, err := st.ApplySnapshot(ctx, store.Snapshot{HouseID: house, Kind: listing.Commodity, FetchedAt: at, SHA256: fmt.Sprint(house, at)}, l); err != nil {
		t.Fatal(err)
	}
}

func one(t *testing.T, st *store.Store, it Item, now time.Time) Row {
	t.Helper()
	v, err := Price(ctx, st.DB, houses, []List{{Name: "x", Hours: 24, Items: []Item{it}}}, now)
	if err != nil {
		t.Fatal(err)
	}
	return v[0].Rows[0]
}

func TestBuyOnlyAtOrUnderTheUsualPrice(t *testing.T) {
	st := open(t)
	now := time.Now()
	for h := int64(10); h >= 1; h-- {
		scan(t, st, 113, now.Unix()-h*3600, [3]int64{1, 5, 100})
	}
	scan(t, st, 113, now.Unix()-60, [3]int64{1, 3, 90}, [3]int64{1, 4, 100}, [3]int64{1, 50, 130})

	r := one(t, st, Item{Item: 1, Need: 10}, now)
	if r.Usual != 100 || r.Best != 90 || r.Status != BuySome || r.Ready != 7 || !r.CostOK || r.Cost != 3*90+4*100+3*130 {
		t.Fatalf("%+v", r)
	}
	if want := []Offer{{"horde", 7, 100, now.Unix() - 60}}; !reflect.DeepEqual(r.Offers, want) {
		t.Errorf("offers %+v", r.Offers)
	}
	if r := one(t, st, Item{Item: 1, Need: 10, Have: 4}, now); r.Status != Buy || r.Ready != 6 {
		t.Errorf("6 left, 7 cheap: %+v", r)
	}
	if r := one(t, st, Item{Item: 1, Need: 10, Have: 10}, now); r.Status != Done || r.Cost != 0 {
		t.Errorf("complete: %+v", r)
	}
	if r := one(t, st, Item{Item: 1, Need: 100}, now); r.CostOK {
		t.Errorf("only 57 are listed: %+v", r)
	}
	scan(t, st, 113, now.Unix()-30, [3]int64{1, 3, 150})
	if r := one(t, st, Item{Item: 1, Need: 1}, now); r.Status != Wait {
		t.Errorf("dearer than usual: %+v", r)
	}
	if r := one(t, st, Item{Item: 2, Need: 1}, now); r.Status != None {
		t.Errorf("never listed: %+v", r)
	}
}

// The usual price is the cheaper house's, so a dear house's own median never makes it a buy.
func TestCheaperHouseSetsThePrice(t *testing.T) {
	st := open(t)
	now := time.Now()
	for h := int64(10); h >= 1; h-- {
		scan(t, st, 113, now.Unix()-h*3600, [3]int64{1, 1, 100})
		scan(t, st, 116, now.Unix()-h*3600, [3]int64{1, 1, 300})
	}
	scan(t, st, 113, now.Unix()-60, [3]int64{2, 1, 5})
	scan(t, st, 116, now.Unix()-60, [3]int64{1, 1, 250})
	if r := one(t, st, Item{Item: 1, Need: 1}, now); r.Usual != 100 || r.Status != Wait || r.Where != "blackwater" {
		t.Errorf("%+v", r)
	}
	scan(t, st, 116, now.Unix()-30, [3]int64{1, 1, 80})
	if r := one(t, st, Item{Item: 1, Need: 1}, now); r.Status != Buy || r.Offers[0].Faction != "blackwater" {
		t.Errorf("%+v", r)
	}
}

func TestTooLittleHistoryGivesNoAdvice(t *testing.T) {
	st := open(t)
	now := time.Now()
	scan(t, st, 113, now.Unix()-60, [3]int64{1, 1, 100})
	if r := one(t, st, Item{Item: 1, Need: 1}, now); r.Status != Unknown || r.Best != 100 {
		t.Errorf("%+v", r)
	}
}

func TestFinishedItemCheaperThanThePieces(t *testing.T) {
	st := open(t)
	now := time.Now()
	scan(t, st, 113, now.Unix()-60, [3]int64{1, 1, 700}, [3]int64{2, 1, 600}, [3]int64{9, 1, 1000})
	l := List{Name: "x", Hours: 24, Finished: 9, Items: []Item{{Item: 1, Need: 1}, {Item: 2, Need: 1}}}
	price := func() View {
		v, err := Price(ctx, st.DB, houses, []List{l}, now)
		if err != nil {
			t.Fatal(err)
		}
		return v[0]
	}
	if v := price(); !v.Cheaper || v.Now != 1300 || v.Remaining != 2 || v.WholeNet != 950 {
		t.Errorf("%+v", v)
	}
	l.Items[0].Have, l.Items[0].Paid = 1, 650
	if v := price(); v.Cheaper || v.Now != 600 || v.Remaining != 1 || v.Spent != 650 {
		t.Errorf("%+v", v)
	}
}

// Pieces that make several are compared with buying that many, not one.
func TestFinishedItemMadeInBatches(t *testing.T) {
	st := open(t)
	now := time.Now()
	scan(t, st, 113, now.Unix()-60, [3]int64{1, 1, 1500}, [3]int64{9, 5, 1000})
	l := List{Name: "x", Hours: 24, Finished: 9, Makes: 2, Items: []Item{{Item: 1, Need: 1}}}
	v, err := Price(ctx, st.DB, houses, []List{l}, now)
	if err != nil || v[0].Cheaper || v[0].Whole.Cost != 2000 || v[0].WholeNet != 1900 {
		t.Fatalf("%+v %v", v, err)
	}
}

// Ticking a piece and then typing its price must keep the tick.
func TestApplyChangesOnlyTheFieldsSent(t *testing.T) {
	one, paid := int64(1), int64(500)
	l := List{Items: []Item{{Item: 7, Need: 1}}}
	l.Apply(Change{Item: 7, Have: &one})
	l.Apply(Change{Item: 7, Paid: &paid})
	if want := []Item{{7, 1, 1, 500}}; !reflect.DeepEqual(l.Items, want) {
		t.Fatalf("%+v", l.Items)
	}
}

func deck(t *testing.T, st *store.Store) {
	t.Helper()
	for i, r := range ranks {
		st.SetItem(ctx, store.Item{ID: int64(10 + i), Name: r + " of Beasts"})
	}
	st.SetItem(ctx, store.Item{ID: 30, Name: "Beasts Deck"})
	st.SetItem(ctx, store.Item{ID: 31, Name: "Storms Deck"}) // its cards aren't known
	st.SetItem(ctx, store.Item{ID: 40, Name: "Thing"})
	st.SetItem(ctx, store.Item{ID: 252561, Name: "Living Crown"})
}

func TestNewFillsInThePieces(t *testing.T) {
	st := open(t)
	deck(t, st)
	d, err := Decks(ctx, st.DB)
	if err != nil || len(d) != 1 || d[0].ID != 30 {
		t.Fatalf("%+v %v", d, err)
	}
	l, err := New(ctx, st.DB, 30)
	if err != nil || l.Finished != 30 || len(l.Items) != 8 || l.Items[0].Item != 10 || l.Items[7].Item != 17 {
		t.Fatalf("deck: %+v %v", l, err)
	}
	l, err = New(ctx, st.DB, 252561)
	if err != nil || l.Finished != 252561 || len(l.Items) != 7 || l.Items[0].Need != 20 {
		t.Fatalf("recipe: %+v %v", l, err)
	}
	st.SetItem(ctx, store.Item{ID: 1017, Name: "Seasoned Wolf Kabob"})
	if l, err = New(ctx, st.DB, 1017); err != nil || l.Makes != 3 {
		t.Fatalf("recipe making 3: %+v %v", l, err)
	}
	l, err = New(ctx, st.DB, 40)
	if err != nil || l.Finished != 0 || !reflect.DeepEqual(l.Items, []Item{{Item: 40, Need: 1}}) {
		t.Fatalf("plain item: %+v %v", l, err)
	}
	if _, err := New(ctx, st.DB, 999); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown item: %v", err)
	}
}

func TestListRoundTrip(t *testing.T) {
	st := open(t)
	id, err := Create(ctx, st.DB, List{Name: " Deck ", Items: []Item{{Item: 1, Need: 1}, {Item: 2, Need: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	// Two devices each tick a different card.
	for i := int64(1); i <= 2; i++ {
		if err := Update(ctx, st.DB, id, func(l *List) error { l.Set(Item{Item: i, Need: 1, Have: 1, Paid: i}); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	all, err := All(ctx, st.DB)
	want := []List{{ID: id, Name: "Deck", Hours: 24, Items: []Item{{1, 1, 1, 1}, {2, 1, 1, 2}}}}
	if err != nil || !reflect.DeepEqual(all, want) {
		t.Fatalf("%+v %v", all, err)
	}
	if err := Update(ctx, st.DB, id, func(l *List) error { l.Hours = 5; return nil }); !errors.Is(err, ErrInvalid) {
		t.Errorf("bad hours: %v", err)
	}
	if err := Update(ctx, st.DB, 99, func(*List) error { return nil }); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing list: %v", err)
	}
	if err := Delete(ctx, st.DB, id); err != nil {
		t.Fatal(err)
	}
	if err := Delete(ctx, st.DB, id); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted twice: %v", err)
	}
}

// A house whose feed stalled keeps its last listings open: they must not hide the other's bargain.
func TestStalledHouseIsLeftOut(t *testing.T) {
	st := open(t)
	now := time.Now()
	for h := int64(15); h >= 5; h-- {
		scan(t, st, 116, now.Unix()-h*3600, [3]int64{1, 1, 80})
	}
	r := one(t, st, Item{Item: 1, Need: 1}, now)
	if r.Best != 80 || r.AsOf != now.Unix()-5*3600 {
		t.Errorf("the only prices there are, with their age: %+v", r)
	}
	for h := int64(10); h >= 1; h-- {
		scan(t, st, 113, now.Unix()-h*3600, [3]int64{1, 1, 70})
	}
	scan(t, st, 116, now.Unix()-4*3600, [3]int64{1, 1, 50})
	scan(t, st, 113, now.Unix()-60, [3]int64{1, 1, 60})
	r = one(t, st, Item{Item: 1, Need: 1}, now)
	if r.Status != Buy || r.Best != 60 || r.Where != "horde" || r.AsOf != now.Unix()-60 {
		t.Errorf("%+v", r)
	}
}
