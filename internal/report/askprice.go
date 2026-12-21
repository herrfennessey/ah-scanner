package report

import (
	"cmp"
	"slices"
)

// What to list an item at. One rule for the in-game tooltip, the Professions page and the craft
// signal, so they never disagree. The evidence (Horde, Nov 21 – Dec 16): listings within 10% of the
// median paid had 18% confirmed sold, 8% at 10–25% over and 4% above that; with nothing else
// listed, 36% sold at the usual price, 26% at 5–50% over and 10% at more than double.

// minUsualBuys is how many purchases a window needs before its median counts as the usual price.
const minUsualBuys = 3

// Buy is N purchases at one unit price; Days is the smallest window they fall in: 1, 7 or 14.
type Buy struct {
	Price, N int64
	Days     int
}

// Usual is what buyers usually pay per unit: the median of N purchases over Window ("24h", "7d" or
// "14d"). Few: under minUsualBuys purchases to go by. Zero when there are none.
type Usual struct {
	Price, N int64
	Window   string
	Few      bool
}

// UsualPrice is the median paid over the shortest window with enough purchases, else over
// whatever 14 days hold. Each purchase counts once, whatever its size.
func UsualPrice(buys []Buy) Usual {
	s := slices.Clone(buys)
	slices.SortFunc(s, func(a, b Buy) int { return cmp.Compare(a.Price, b.Price) })
	for _, w := range []struct {
		days int
		name string
	}{{1, "24h"}, {7, "7d"}, {14, "14d"}} {
		var n int64
		for _, b := range s {
			if b.Days <= w.days {
				n += b.N
			}
		}
		if n >= minUsualBuys || (w.days == 14 && n > 0) {
			return Usual{Price: medianPaid(s, w.days, n), N: n, Window: w.name, Few: n < minUsualBuys}
		}
	}
	return Usual{}
}

// medianPaid is the middle price of the n purchases within days, the upper one of an even count.
// s is sorted by price.
func medianPaid(s []Buy, days int, n int64) int64 {
	var c int64
	for _, b := range s {
		if b.Days > days {
			continue
		}
		if c += b.N; c > n/2 {
			return b.Price
		}
	}
	return 0
}

// AskPrice is what to list at: the cheapest listing, but no more than 10% over the usual price
// (buyers rarely pay that); the usual price with nothing listed; the cheapest with no sales to
// judge it by. 0 stands for "none" in both arguments and the result.
func AskPrice(cheapest, usual int64) int64 {
	switch {
	case usual <= 0:
		return cheapest
	case cheapest <= 0:
		return usual
	}
	return min(cheapest, usual*11/10)
}

// Dipped says the item is listed over 10% under its usual price, so waiting may pay.
func Dipped(cheapest, usual int64) bool {
	return cheapest > 0 && cheapest*10 < usual*9
}
