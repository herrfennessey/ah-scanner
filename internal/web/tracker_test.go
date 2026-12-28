package web

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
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
