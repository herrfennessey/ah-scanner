package upgrade

import (
	"math"
	"testing"
)

func l40Inputs() RestoInputs {
	return RestoInputs{Level: 40, Int: 150, Spirit: 140, HP: 60, MP5: 5, CritPct: 5, Talents: DefaultTalents(40)}
}

func preRaidInputs() RestoInputs {
	return RestoInputs{Level: 60, Int: 260, Spirit: 280, HP: 550, MP5: 30, CritPct: 15, Talents: DefaultTalents(60)}
}

func positive(t *testing.T, what string, w RestoWeights) {
	t.Helper()
	if w.HP != 1 {
		t.Errorf("%s: HP weight %v, want 1", what, w.HP)
	}
	for k, v := range map[string]float64{"Spirit": w.Spirit, "MP5": w.MP5, "Int": w.Int, "Crit": w.Crit} {
		if !(v > 0) || math.IsInf(v, 0) {
			t.Errorf("%s: %s weight %v, want finite and > 0", what, k, v)
		}
	}
}

func TestWeightsFiniteAtEveryLevel(t *testing.T) {
	for _, l := range []int{10, 12, 24, 39, 40, 59, 60} {
		x := float64(l)
		in := RestoInputs{Level: l, Int: 4 * x, Spirit: 4 * x, HP: x, MP5: x / 10, CritPct: 5, Talents: DefaultTalents(l)}
		w, err := ComputeResto(in, RestoProfileFor(l))
		if err != nil {
			t.Fatalf("L%d: %v", l, err)
		}
		positive(t, "L"+itoa(l), w)
	}
}

func itoa(n int) string { return string(rune('0'+n/10)) + string(rune('0'+n%10)) }

func TestSurplusStillWeighs(t *testing.T) {
	in := l40Inputs()
	in.MP5 = 500
	w, err := ComputeResto(in, RestoProfileFor(40))
	if err != nil {
		t.Fatal(err)
	}
	if w.DrinkSec >= 0 {
		t.Errorf("DrinkSec %v, want < 0 (mana to spare)", w.DrinkSec)
	}
	positive(t, "surplus", w)
}

func TestProfileModes(t *testing.T) {
	if RestoProfiles["leveling"].Mode != "drink" || RestoProfiles["dungeon60"].Mode != "throughput" {
		t.Fatal("levelling values drinking time, dungeons at 60 healing per pull")
	}
	if len(RestoProfiles["dungeon60"].PullSecs) == 0 {
		t.Fatal("throughput needs pull lengths")
	}
}

func TestRestoProfileFor(t *testing.T) {
	if RestoProfileFor(59).Key != "leveling" || RestoProfileFor(60).Key != "dungeon60" {
		t.Fatal("profile by level")
	}
}

// A sheet whose mana never runs out mid-pull gets nothing from mana stats: Intellect is its crit.
func TestRichSheetIntFallsToCrit(t *testing.T) {
	in := preRaidInputs()
	in.Int, in.MP5 = 600, 1000
	w, err := ComputeResto(in, RestoProfiles["dungeon60"])
	if err != nil {
		t.Fatal(err)
	}
	if w.ManaLastsSec != -1 {
		t.Fatalf("ManaLastsSec %v, want -1 (never runs out)", w.ManaLastsSec)
	}
	gInt := 1 + 0.02*float64(in.Talents[HotW])
	near(t, "Int = its crit part", w.Int, w.Crit*gInt/restoIPC[60], 1e-6)
	near(t, "MP5", w.MP5, 0, 1e-9)
}

// A sheet that runs dry inside the pulls values mana: MP5 and Intellect's pool count.
func TestThroughputValuesManaWhenItRunsOut(t *testing.T) {
	w, err := ComputeResto(preRaidInputs(), RestoProfiles["dungeon60"])
	if err != nil {
		t.Fatal(err)
	}
	if !(w.ManaLastsSec > 0 && w.ManaLastsSec < 180) {
		t.Fatalf("pre-raid sheet's mana lasts %v s, want inside the longest pull", w.ManaLastsSec)
	}
	positive(t, "pre-raid", w)
}

func TestMixIsCasts(t *testing.T) {
	sh := restoSheet{Level: 60, HP: 550, Spirit: 280}
	p := RestoProfiles["dungeon60"]
	p.Mix = map[Spell]float64{Rejuv: 1, HT: 1}
	_, mana, _ := mixMeans(sh, DefaultTalents(60), p)
	near(t, "mean cost", mana, (335+755)/2.0, 1e-9)
}

func TestSwiftmendShareCapped(t *testing.T) {
	for k, p := range RestoProfiles {
		var sum float64
		for _, v := range p.Mix {
			sum += v
		}
		if share := p.Mix[SwiftmendSpell] / sum; share > 4/p.CPM+1e-9 {
			t.Errorf("%s: Swiftmend %.2f of casts, over one per 15 s at %v casts/min", k, share, p.CPM)
		}
	}
}

func TestRestoRejectsBadLevel(t *testing.T) {
	in := l40Inputs()
	in.Level = 9
	if _, err := ComputeResto(in, RestoProfileFor(9)); err == nil {
		t.Error("level 9 should fail")
	}
}

// The pre-raid guides pick Mooncloth Shoulders (37 healing, 11 Spirit) over Living Shoulders
// (31 healing, 13 Spirit). A failure here means "look", not "retune until green".
func TestPreRaidShoulders(t *testing.T) {
	w, err := ComputeResto(preRaidInputs(), RestoProfiles["dungeon60"])
	if err != nil {
		t.Fatal(err)
	}
	if mooncloth, living := 37+11*w.Spirit, 31+13*w.Spirit; mooncloth <= living {
		t.Errorf("Spirit %.2f: Living Shoulders %.1f beat Mooncloth %.1f", w.Spirit, living, mooncloth)
	}
}

// Innervate's 6 min cooldown runs through the pull and the time between pulls: a 30 s pull with 60 s
// between gets a quarter of one, not a whole one (review finding).
func TestThroughputInnervateOnCooldown(t *testing.T) {
	in := preRaidInputs()
	p := RestoProfiles["dungeon60"]
	p.PullSecs, p.GapSec, p.CPM = []float64{30}, 60, 1000 // mana-limited
	sh := restoSheet{Level: 60, Int: in.Int, Spirit: in.Spirit, HP: in.HP, MP5: in.MP5, CritPct: in.CritPct, MaxMana: 4864}
	perCast, C, inRate, fNorm := pullParts(sh, in.Talents, p)
	want := (sh.MaxMana + inRate*30 + innervateMana(sh, fNorm, 0.25)) / C * perCast
	near(t, "healing", pullHealing(sh, in.Talents, p), want, 1e-6)
}

// Spare mana is credited at the real sheet's drinking rate, so more Spirit never shrinks the credit
// (review finding: Spirit went negative at low levels with large surplus).
func TestSurplusSpiritPositiveLowLevel(t *testing.T) {
	for _, l := range []int{10, 20, 27} {
		x := float64(l)
		in := RestoInputs{Level: l, Int: 4 * x, Spirit: 4 * x, HP: x, MP5: 2000, CritPct: 5, Talents: DefaultTalents(l)}
		w, err := ComputeResto(in, RestoProfileFor(l))
		if err != nil {
			t.Fatal(err)
		}
		positive(t, "L"+itoa(l)+" surplus", w)
	}
}
