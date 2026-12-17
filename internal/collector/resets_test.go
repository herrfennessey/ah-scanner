package collector

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/report"
)

func TestResetAlert(t *testing.T) {
	srv, got := fakeNtfy(t, http.StatusOK)
	c := failingCollector(srv.URL)
	now := time.Now()
	r := []report.Reset{{Item: 7, Name: "Widget", Units: 100, BuyUpTo: 2500, Cost: 250000, SellAt: 3500, Profit: 79500, Bought12: 40}}
	c.sendResets(context.Background(), r, now)
	if len(*got) != 1 {
		t.Fatalf("want one push, got %d", len(*got))
	}
	p := (*got)[0]
	if p.title != "Buy out: Widget" || p.prio != "4" || p.tags != "moneybag" || p.click != "http://nuc:4653/#/item/7" {
		t.Fatalf("headers %+v", p)
	}
	for _, want := range []string{"Buy all 100 at 25s00c or less", "25g00s00c", "relist at 35s00c", "7g95s00c", "40 purchases"} {
		if !strings.Contains(p.body, want) {
			t.Errorf("no %q in %q", want, p.body)
		}
	}
	c.sendResets(context.Background(), r, now.Add(time.Hour))
	if len(*got) != 1 {
		t.Fatal("the same dump must alert once")
	}
	c.sendResets(context.Background(), r, now.Add(13*time.Hour))
	if len(*got) != 2 {
		t.Fatal("a dump half a day later is a new one")
	}
}

func TestUndeliveredResetIsRetried(t *testing.T) {
	srv, got := fakeNtfy(t, http.StatusTooManyRequests)
	c := failingCollector(srv.URL)
	r := []report.Reset{{Item: 7, Name: "Widget"}}
	c.sendResets(context.Background(), r, time.Now())
	c.sendResets(context.Background(), r, time.Now())
	if len(*got) != 2 {
		t.Fatalf("got %d sends", len(*got))
	}
}

// Items still quiet from an earlier alert must not use up the scan's alerts.
func TestQuietItemsDontCountTowardTheResetLimit(t *testing.T) {
	srv, got := fakeNtfy(t, http.StatusOK)
	c := failingCollector(srv.URL)
	now := time.Now()
	r := []report.Reset{{Item: 1, Name: "A"}, {Item: 2, Name: "B"}, {Item: 3, Name: "C"}}
	c.sendResets(context.Background(), r, now)
	for i := int64(4); i <= 7; i++ {
		r = append(r, report.Reset{Item: i, Name: "New"})
	}
	c.sendResets(context.Background(), r, now.Add(time.Hour))
	if len(*got) != 2*resetMax {
		t.Fatalf("got %d pushes, want %d: the first scan's, then as many new items", len(*got), 2*resetMax)
	}
}
