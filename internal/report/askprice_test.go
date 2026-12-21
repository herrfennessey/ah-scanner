package report

import "testing"

func TestAskPrice(t *testing.T) {
	for _, c := range []struct{ cheapest, usual, want int64 }{
		{2000, 2390, 2000}, // under usual: match the cheapest
		{2500, 2390, 2500}, // up to 10% over: match it
		{3900, 2370, 2607}, // further over: usual + 10%
		{0, 2390, 2390},    // nothing listed
		{500, 0, 500},      // no sales
		{0, 0, 0},
	} {
		if got := AskPrice(c.cheapest, c.usual); got != c.want {
			t.Errorf("AskPrice(%d, %d) = %d, want %d", c.cheapest, c.usual, got, c.want)
		}
	}
}

func TestDipped(t *testing.T) {
	if !Dipped(899, 1000) || Dipped(900, 1000) || Dipped(0, 1000) || Dipped(500, 0) {
		t.Error("dipped means listed at over 10% under a known usual price")
	}
}

func TestUsualPrice(t *testing.T) {
	for name, c := range map[string]struct {
		buys []Buy
		want Usual
	}{
		"24h":      {[]Buy{{100, 2, 1}, {200, 1, 1}, {900, 9, 7}}, Usual{100, 3, "24h", false}},
		"7d":       {[]Buy{{100, 2, 1}, {300, 3, 7}}, Usual{300, 5, "7d", false}},
		"14d":      {[]Buy{{100, 1, 1}, {300, 2, 14}}, Usual{300, 3, "14d", false}},
		"few":      {[]Buy{{500, 1, 14}}, Usual{500, 1, "14d", true}},
		"even: up": {[]Buy{{100, 2, 1}, {200, 2, 1}}, Usual{200, 4, "24h", false}},
		"none":     {nil, Usual{}},
	} {
		if got := UsualPrice(c.buys); got != c.want {
			t.Errorf("%s: got %+v, want %+v", name, got, c.want)
		}
	}
}
