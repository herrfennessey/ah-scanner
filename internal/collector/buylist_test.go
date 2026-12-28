package collector

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/buylist"
	"github.com/herrfennessey/ah-scanner/internal/listing"
	"github.com/herrfennessey/ah-scanner/internal/orderbook"
	"github.com/herrfennessey/ah-scanner/internal/store"
)

func bargainView(now time.Time, best int64) buylist.View {
	row := func(id int64, name string, ready, best int64) buylist.Row {
		return buylist.Row{Item: buylist.Item{Item: id, Need: 1}, ItemInfo: orderbook.ItemInfo{Name: name}, Ready: ready, Best: best,
			Usual: 95000, Where: "horde", AsOf: now.Unix() - 60}
	}
	return buylist.View{List: buylist.List{ID: 1, Name: "Beasts Deck"}, Remaining: 2,
		Rows: []buylist.Row{row(1, "Ace of Beasts", 1, best), row(2, "Two of Beasts", 0, 140000)}}
}

func TestBargainAlert(t *testing.T) {
	srv, got := fakeNtfy(t, http.StatusOK)
	c := failingCollector(srv.URL)
	now := time.Now()
	send := func(at time.Time, best int64) int {
		c.sendBargains(context.Background(), bargainView(at, best), at)
		return len(*got)
	}
	if send(now, 90000) != 1 {
		t.Fatalf("want one push, got %d", len(*got))
	}
	p := (*got)[0]
	if p.title != "Buy now: Ace of Beasts" || p.click != "http://nuc:4653/#/tracker" {
		t.Fatalf("headers %+v", p)
	}
	if !strings.Contains(p.body, "Ace of Beasts: 9g00s00c on Horde (usually 9g50s00c)") || strings.Contains(p.body, "Two of") || !strings.Contains(p.body, "2 of 2 still to get") {
		t.Errorf("body %q", p.body)
	}
	if send(now.Add(time.Hour), 89000) != 1 {
		t.Error("the same bargain an hour later must stay quiet")
	}
	if send(now.Add(2*time.Hour), 70000) != 2 {
		t.Error("a much better price is news")
	}
	if send(now.Add(9*time.Hour), 90000) != 3 {
		t.Error("hours later it's a new bargain")
	}
}

func TestBargainAlertSkips(t *testing.T) {
	srv, got := fakeNtfy(t, http.StatusOK)
	c := failingCollector(srv.URL)
	now := time.Now()
	old := bargainView(now, 90000)
	old.Rows[0].AsOf = now.Add(-time.Hour).Unix()
	c.sendBargains(context.Background(), old, now)
	owned := bargainView(now, 90000)
	owned.Rows[0].Have = 1
	c.sendBargains(context.Background(), owned, now)
	few := bargainView(now, 90000)
	few.Rows[0].Need, few.Rows[0].Ready = 20, 2
	c.sendBargains(context.Background(), few, now)
	if len(*got) != 0 {
		t.Fatalf("old prices, owned items and 2 of 20 must not push: %+v", *got)
	}
}

// One cheap unit on a house scanned an hour ago must not hide a fresh stack on the other.
func TestBargainAcrossHouses(t *testing.T) {
	srv, got := fakeNtfy(t, http.StatusOK)
	c := failingCollector(srv.URL)
	now := time.Now()
	v := bargainView(now, 90000)
	r := &v.Rows[0]
	r.Need, r.Ready, r.Where, r.AsOf = 20, 20, "blackwater", now.Unix()-3600
	r.Offers = []buylist.Offer{{Faction: "horde", Units: 19, UpTo: 95000, AsOf: now.Unix() - 60}, {Faction: "blackwater", Units: 1, UpTo: 90000, AsOf: r.AsOf}}
	c.sendBargains(context.Background(), v, now)
	if len(*got) != 1 || !strings.Contains((*got)[0].body, "20 of the 20 you need, 19 on Horde up to 9g50s00c, 1 on Blackwater up to 9g00s00c") {
		t.Fatalf("%+v", *got)
	}
}

func TestUndeliveredBargainIsRetried(t *testing.T) {
	srv, got := fakeNtfy(t, http.StatusTooManyRequests)
	c := failingCollector(srv.URL)
	now := time.Now()
	c.sendBargains(context.Background(), bargainView(now, 90000), now)
	c.sendBargains(context.Background(), bargainView(now, 90000), now)
	if len(*got) != 2 {
		t.Fatalf("got %d sends", len(*got))
	}
}

func TestAlertBargainsFromStoredLists(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx, now := context.Background(), time.Now()
	st.SetItem(ctx, store.Item{ID: 7, Name: "Ace of Beasts"})
	for h := int64(10); h >= 0; h-- {
		price, at := int64(100000), now.Unix()-h*3600-60
		if h == 0 {
			price = 80000
		}
		sn := store.Snapshot{HouseID: 113, Kind: listing.Gear, FetchedAt: at, SHA256: fmt.Sprint(at)}
		if _, err := st.ApplySnapshot(ctx, sn, []listing.Listing{{AuctionID: 100 - h, ItemID: 7, Quantity: 1, UnitPrice: price, Buyout: price, TimeLeft: listing.Long}}); err != nil {
			t.Fatal(err)
		}
	}
	id, err := buylist.Create(ctx, st.DB, buylist.List{Name: "Deck", Items: []buylist.Item{{Item: 7, Need: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	srv, got := fakeNtfy(t, http.StatusOK)
	run := func(change func(*buylist.List)) int {
		t.Helper()
		if err := buylist.Update(ctx, st.DB, id, func(l *buylist.List) error { change(l); return nil }); err != nil {
			t.Fatal(err)
		}
		c := failingCollector(srv.URL)
		c.Store, c.Houses = st, []House{{ID: 113, Faction: "horde", Cut: 0.05}}
		c.alertBargains(ctx, now)
		return len(*got)
	}
	if n := run(func(l *buylist.List) { l.Quiet = true }); n != 0 {
		t.Fatalf("a quiet list pushed %d", n)
	}
	if n := run(func(l *buylist.List) { l.Quiet = false }); n != 1 {
		t.Fatalf("want one push, got %d", n)
	}
	if n := run(func(l *buylist.List) { l.Items[0].Have = 1 }); n != 1 {
		t.Fatalf("a card you have pushed: %d", n)
	}
}

// Data downloaded late (after downtime) is as old as when it was published, not as its download.
func TestNoAlertForOldDataFetchedNow(t *testing.T) {
	for _, tc := range []struct {
		published time.Duration
		want      int
	}{{2 * time.Minute, 1}, {40 * time.Minute, 0}} {
		st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		ctx, now := context.Background(), time.Now()
		st.SetItem(ctx, store.Item{ID: 7, Name: "Ace of Beasts"})
		for h := int64(10); h >= 0; h-- {
			price, at := int64(100000), now.Add(-tc.published).Unix()-h*3600
			if h == 0 {
				price = 80000
			}
			sn := store.Snapshot{HouseID: 113, Kind: listing.Gear, FetchedAt: now.Unix() - h, LastModified: at, SHA256: fmt.Sprint(at)}
			if _, err := st.ApplySnapshot(ctx, sn, []listing.Listing{{AuctionID: 100 - h, ItemID: 7, Quantity: 1, UnitPrice: price, Buyout: price, TimeLeft: listing.Long}}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := buylist.Create(ctx, st.DB, buylist.List{Name: "Deck", Items: []buylist.Item{{Item: 7, Need: 1}}}); err != nil {
			t.Fatal(err)
		}
		srv, got := fakeNtfy(t, http.StatusOK)
		c := failingCollector(srv.URL)
		c.Store, c.Houses = st, []House{{ID: 113, Faction: "horde", Cut: 0.05}}
		c.alertBargains(ctx, now)
		if len(*got) != tc.want {
			t.Errorf("published %v ago: %d pushes, want %d", tc.published, len(*got), tc.want)
		}
	}
}

// Alerts go out before the flips are refreshed, so a dead endpoint must not cost a timeout per list.
func TestDeadEndpointStopsBargains(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "ahc.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx, now := context.Background(), time.Now()
	st.SetItem(ctx, store.Item{ID: 7, Name: "Ace of Beasts"})
	for h := int64(10); h >= 0; h-- {
		at := now.Unix() - h*3600 - 60
		if _, err := st.ApplySnapshot(ctx, store.Snapshot{HouseID: 113, Kind: listing.Gear, FetchedAt: at, SHA256: fmt.Sprint(at)},
			[]listing.Listing{{AuctionID: 1, ItemID: 7, Quantity: 1, UnitPrice: 100, Buyout: 100, TimeLeft: listing.Long}}); err != nil {
			t.Fatal(err)
		}
	}
	for range 5 {
		if _, err := buylist.Create(ctx, st.DB, buylist.List{Name: "Deck", Items: []buylist.Item{{Item: 7, Need: 1}}}); err != nil {
			t.Fatal(err)
		}
	}
	srv, got := fakeNtfy(t, http.StatusInternalServerError)
	c := failingCollector(srv.URL)
	c.Store, c.Houses = st, []House{{ID: 113, Faction: "horde", Cut: 0.05}}
	c.alertBargains(ctx, now)
	if len(*got) != bargainFails {
		t.Fatalf("%d sends, want %d", len(*got), bargainFails)
	}
}
