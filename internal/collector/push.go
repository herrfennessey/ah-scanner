package collector

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Push is one phone notification, sent to alert.url as a plain-text body with ntfy's headers.
// A Home Assistant webhook ignores the headers and still gets the text.
type Push struct {
	Title    string
	Body     string
	Priority int      // ntfy 1 (min) to 5 (urgent: breaks through Do Not Disturb); 0 = server default (3)
	Tags     []string // ntfy tags; emoji short codes such as "warning" show as icons
	Page     string   // web UI route to open on tap, e.g. "#/status"; needs alert.click
}

// A hung alert endpoint must not stall the collect loop.
var alertClient = &http.Client{Timeout: 15 * time.Second}

// push sends p to alert.url. It fails if the endpoint can't be reached or doesn't answer 2xx, so
// callers can retry; it does nothing without alert.url.
func (c *Collector) push(ctx context.Context, p Push) error {
	if c.Cfg.Alert.URL == "" {
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Cfg.Alert.URL, strings.NewReader(p.Body))
	if err != nil {
		return err
	}
	if p.Title != "" {
		req.Header.Set("Title", p.Title)
	}
	if p.Priority > 0 {
		req.Header.Set("Priority", strconv.Itoa(p.Priority))
	}
	if len(p.Tags) > 0 {
		req.Header.Set("Tags", strings.Join(p.Tags, ","))
	}
	if p.Page != "" && c.Cfg.Alert.Click != "" {
		req.Header.Set("Click", c.Cfg.Alert.Click+"/"+p.Page)
	}
	resp, err := alertClient.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("alert endpoint answered %s", resp.Status)
	}
	return nil
}
