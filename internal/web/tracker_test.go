package web

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/buylist"
	"github.com/herrfennessey/ah-scanner/internal/listing"
	"github.com/herrfennessey/ah-scanner/internal/store"
)

func TestTrackerAPI(t *testing.T) {
	srv, _ := fixture(t, "")
	do := func(method, path, ctype, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		req.Header.Set("Content-Type", ctype)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	const js = "application/json"
	if code, _ := do("POST", "/api/tracker", "text/plain", `{"item":7069}`); code != 415 {
		t.Errorf("a form another site could post: %d", code)
	}
	if code, _ := do("POST", "/api/tracker", js, `{"item":404}`); code != 400 {
		t.Errorf("unknown item: %d", code)
	}
	if code, b := do("POST", "/api/tracker", js, `{"item":7069}`); code != 200 || !strings.Contains(b, `"id":1`) {
		t.Fatalf("create: %d %s", code, b)
	}
	if code, b := do("PATCH", "/api/tracker/1", js, `{"set":{"item":7069,"need":5,"have":2,"paid":4000},"quiet":true}`); code != 200 {
		t.Fatalf("change: %d %s", code, b)
	}
	if code, _ := do("PATCH", "/api/tracker/1", js, `{"set":{"item":7069,"need":0}}`); code != 400 {
		t.Errorf("bad amount: %d", code)
	}
	_, b := do("GET", "/api/tracker", "", "")
	var out struct {
		Lists []struct {
			Name  string
			Quiet bool
			Spent int64
			Now   int64
			Rows  []struct {
				Need, Have, Best int64
				Name, Status     string
			}
		}
	}
	if err := json.Unmarshal([]byte(b), &out); err != nil || len(out.Lists) != 1 {
		t.Fatalf("%v %s", err, b)
	}
	l := out.Lists[0]
	if l.Name != "Elemental Air" || !l.Quiet || l.Spent != 4000 || l.Now != 3*2289 || l.Rows[0].Have != 2 || l.Rows[0].Best != 2289 || l.Rows[0].Status != "unknown" {
		t.Errorf("%+v", l)
	}
	if code, _ := do("DELETE", "/api/tracker/1", "", ""); code != 200 {
		t.Errorf("delete: %d", code)
	}
	if code, _ := do("DELETE", "/api/tracker/1", "", ""); code != 404 {
		t.Errorf("delete again: %d", code)
	}
}

// The addon file carries what's still needed as of the request, not the last scan.
func TestAddonDataCarriesTheShoppingList(t *testing.T) {
	srv, st := fixture(t, "")
	if err := st.SaveAddonCache(context.Background(), 1, []byte("AHC_DATA = {\nv=2,\n}\n")); err != nil {
		t.Fatal(err)
	}
	get := func() string {
		t.Helper()
		res, err := http.Get(srv.URL + "/api/addon/data.lua")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return string(b)
	}
	if got := get(); got != "AHC_DATA = {\nv=2,\n}\n" {
		t.Errorf("no lists: %q", got)
	}
	add := func(l buylist.List) int64 {
		t.Helper()
		id, err := buylist.Create(context.Background(), st.DB, l)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	id := add(buylist.List{Name: "Potions", Items: []buylist.Item{{Item: 7069, Need: 5, Have: 2}}})
	add(buylist.List{Name: `My "set"`, Items: []buylist.Item{{Item: 7069, Need: 1}}})
	want := "AHC_DATA = {\nv=2,\nwants={\n[7069]={nm=\"Elemental Air\",f=\"Potions, My \\\"set\\\"\",n=6,l=4,u=0},\n},\n}\n"
	if got := get(); got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
	if err := buylist.Update(context.Background(), st.DB, id, func(l *buylist.List) error { l.Items[0].Have = 5; return nil }); err != nil {
		t.Fatal(err)
	}
	// The five of the finished list still count, or carrying them would hide the one still needed.
	if got := get(); !strings.Contains(got, `f="My \"set\"",n=6,l=1,`) {
		t.Errorf("ticked off: %q", got)
	}
	// Prices from two days ago: a one-day list has no usual price, a three-day one does. The known one
	// counts, whichever list is older.
	for i := int64(0); i < 8; i++ {
		at := time.Now().Unix() - 50*3600 + i*3600
		if _, err := st.ApplySnapshot(context.Background(), store.Snapshot{HouseID: 113, Kind: listing.Commodity, FetchedAt: at, LastModified: at, SHA256: fmt.Sprint("old", at)},
			[]listing.Listing{{AuctionID: 9000 + i, ItemID: 7069, Quantity: 1, UnitPrice: 2000, TimeLeft: listing.Long}}); err != nil {
			t.Fatal(err)
		}
	}
	add(buylist.List{Name: "Later", Hours: 72, Items: []buylist.Item{{Item: 7069, Need: 1}}})
	if got := get(); !strings.Contains(got, "n=7,l=2,u=2000}") {
		t.Errorf("known price: %q", got)
	}
	if err := buylist.Update(context.Background(), st.DB, id+1, func(l *buylist.List) error { l.Items[0].Have = 1; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := buylist.Update(context.Background(), st.DB, id+2, func(l *buylist.List) error { l.Items[0].Have = 1; return nil }); err != nil {
		t.Fatal(err)
	}
	if got := get(); strings.Contains(got, "wants") {
		t.Errorf("nothing left to buy: %q", got)
	}
}
