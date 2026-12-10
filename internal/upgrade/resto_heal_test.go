package upgrade

import (
	"math"
	"testing"
)

// The talent list of the logged druid in EV-0274 (wowsims/forever), whose heals the values below fit.
func logBuild() map[Talent]int {
	return map[Talent]int{GoN: 5, ImpRejuv: 3, ImpRegrowth: 5, Genesis: 5, Splendor: 1, Bloom: 1, Swiftmend: 1,
		WildGrowth: 1, Naturalist: 5, LivingSpirit: 3, Reflection: 3}
}

func near(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %.4f, want %.4f (±%v)", what, got, want, tol)
	}
}

var logSheet = restoSheet{Level: 60, HP: 351, Spirit: 300}

func TestRejuvMatchesLog(t *testing.T) {
	c := castOf(Rejuv, logSheet, logBuild(), 0)
	near(t, "heal", c.Heal, 5*321.71, 0.5) // EV-0274: ticks 321.71 at H 351
	near(t, "mana", c.Mana, 335, 0)
	near(t, "cast", c.CastSec, 1.5, 0)
	near(t, "bloom", c.Bloom, 300, 0)
}

func TestRejuvWithoutSplendorTicksFour(t *testing.T) {
	tl := logBuild()
	delete(tl, Splendor)
	near(t, "heal", castOf(Rejuv, logSheet, tl, 0).Heal, 4*321.71, 0.5)
}

func TestRegrowthCritReachesTicks(t *testing.T) {
	sh := logSheet
	sh.CritPct = 15
	direct := (1021 + 0.286*351) * 1.10
	tick := (142 + 0.071*351) * 1.21
	near(t, "heal", castOf(Regrowth, sh, logBuild(), 0).Heal, (direct+9*tick)*1.325, 0.01)
}

func TestBloomNoGiftOfNatureCanCrit(t *testing.T) {
	sh := logSheet
	sh.CritPct = 20
	near(t, "bloom", castOf(Rejuv, sh, logBuild(), 0).Bloom, 300*1.10, 1e-9)
	tl := logBuild()
	tl[GoN] = 0
	near(t, "bloom without GoN", castOf(Rejuv, sh, tl, 0).Bloom, 300*1.10, 1e-9)
}

func TestSwiftmendTakesLargerHoT(t *testing.T) {
	sh := logSheet
	sh.CritPct = 10
	c := castOf(SwiftmendSpell, sh, logBuild(), 0)
	near(t, "mana", c.Mana, 0.2*1244, 1e-9)
	rejuv := 5 * 321.71
	regrowth := 9 * (142 + 0.071*351) * 1.21
	near(t, "heal", c.Heal, math.Max(rejuv, regrowth)*1.05, 1)
	near(t, "bloom", c.Bloom, 0, 0)
}

func TestWildGrowthPerTargets(t *testing.T) {
	c := castOf(WildGrowthSpell, logSheet, logBuild(), 5)
	near(t, "heal", c.Heal, 5*7*(97+0.066*351)*1.21, 0.01)
	near(t, "mana", c.Mana, 1050, 0)
	near(t, "cast", c.CastSec, 2.5, 0)
	near(t, "bloom", c.Bloom, 0, 0)
}

func TestTrainerRanksOnly(t *testing.T) {
	near(t, "HT mana", castOf(HT, logSheet, logBuild(), 0).Mana, 755, 0)
	near(t, "Rejuv mana", castOf(Rejuv, logSheet, logBuild(), 0).Mana, 335, 0)
}

func TestUnlearnedSpellIsZero(t *testing.T) {
	sh := restoSheet{Level: 30, HP: 100, Spirit: 100}
	if c := castOf(WildGrowthSpell, sh, DefaultTalents(30), 5); c != (castValue{}) {
		t.Errorf("Wild Growth at 30: %+v", c)
	}
	if c := castOf(Regrowth, restoSheet{Level: 11}, nil, 0); c != (castValue{}) {
		t.Errorf("Regrowth at 11: %+v", c)
	}
}

func TestDefaultTalentsOrder(t *testing.T) {
	want40 := map[Talent]int{HotW: 5, Naturalist: 5, Bloom: 1, GoN: 5, Swiftmend: 1, Reflection: 3, NS: 1, ImpRejuv: 3,
		LivingSpirit: 3, ImpRegrowth: 3, WildGrowth: 1, Genesis: 0}
	got := DefaultTalents(40)
	for k, v := range want40 {
		if got[k] != v {
			t.Errorf("L40 %s = %d, want %d", k, got[k], v)
		}
	}
	got = DefaultTalents(60)
	for k, v := range map[Talent]int{Genesis: 5, Majesty: 2, Moonglow: 3, Splendor: 1, ImpRegrowth: 5, Tranq: 2} {
		if got[k] != v {
			t.Errorf("L60 %s = %d, want %d", k, got[k], v)
		}
	}
}
