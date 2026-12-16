package collector

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/herrfennessey/ah-scanner/internal/config"
	"github.com/herrfennessey/ah-scanner/internal/listing"
)

type received struct {
	body                     string
	title, prio, tags, click string
}

func fakeNtfy(t *testing.T, status int) (*httptest.Server, *[]received) {
	var got []received
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, received{string(b), r.Header.Get("Title"), r.Header.Get("Priority"), r.Header.Get("Tags"), r.Header.Get("Click")})
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return srv, &got
}

func failingCollector(url string) *Collector {
	cfg := config.Default()
	cfg.Alert.URL, cfg.Alert.Click = url, "http://nuc:4653"
	c := &Collector{Cfg: cfg, Status: NewStatus(), Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	h := House{ID: 116, Faction: "blackwater"}
	for i := 0; i < 3; i++ {
		c.Status.Record(h, listing.Gear, Result{}, errors.New("HTTP 503"))
		c.Status.EndCycle(errors.New("HTTP 503"))
	}
	return c
}

func TestCollectorAlertSendsNtfyHeaders(t *testing.T) {
	srv, got := fakeNtfy(t, http.StatusOK)
	c := failingCollector(srv.URL)
	c.maybeAlert(context.Background())
	if len(*got) != 1 {
		t.Fatalf("want one push, got %d", len(*got))
	}
	r := (*got)[0]
	if r.title != "ahc collector" || r.prio != "4" || r.tags != "warning" || r.click != "http://nuc:4653/#/status" {
		t.Fatalf("headers: %+v", r)
	}
	c.maybeAlert(context.Background())
	if len(*got) != 1 {
		t.Fatal("an ongoing problem must alert once")
	}
}

func TestRejectedAlertIsRetried(t *testing.T) {
	srv, got := fakeNtfy(t, http.StatusTooManyRequests)
	c := failingCollector(srv.URL)
	c.maybeAlert(context.Background())
	c.maybeAlert(context.Background())
	if len(*got) != 2 {
		t.Fatalf("a rejected alert must be sent again next cycle, got %d sends", len(*got))
	}
}

func TestPushWithoutClickBaseSendsNoClick(t *testing.T) {
	srv, got := fakeNtfy(t, http.StatusOK)
	c := failingCollector(srv.URL)
	c.Cfg.Alert.Click = ""
	if err := c.push(context.Background(), Push{Body: "x", Page: "#/status"}); err != nil {
		t.Fatal(err)
	}
	if r := (*got)[0]; r.click != "" || r.prio != "" || r.title != "" {
		t.Fatalf("unset fields must send no headers: %+v", r)
	}
}
