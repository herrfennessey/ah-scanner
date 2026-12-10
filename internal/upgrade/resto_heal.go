package upgrade

import "math"

// Per-cast healing for the Restoration drink-time model (resto.go), from the Forever client's spell
// tables and the combat-log fits in wowsims/forever's EV-0274.

// restoSheet is the character as the model sees it: sheet totals after talents and buffs.
type restoSheet struct {
	Level                                  int
	Int, Spirit, HP, MP5, CritPct, MaxMana float64
}

// castValue is one cast's expected outcome. Heal includes crits but not overheal; Bloom is the
// expected Bloom heal when the HoT runs out (0 for spells that don't trigger it); CastSec is the
// cast time after Naturalist, 1.5 s for an instant (what Omen of Clarity rolls on, EV-0020).
type castValue struct {
	Heal, Bloom, Mana, CastSec float64
}

// trainerRank is the highest rank of s a trainer teaches by level, or nil.
func trainerRank(s Spell, level int) *healRank {
	var r *healRank
	for i, k := range healSpells[s].ranks {
		if k.learn <= level && !k.book {
			r = &healSpells[s].ranks[i]
		}
	}
	return r
}

// critFactor is a heal's expected size over its non-crit: crits heal 1.5× (EV-0274).
func critFactor(pct float64) float64 { return 1 + 0.5*math.Min(1, math.Max(pct, 0)/100) }

// hotTotal is one full application's periodic healing before crits, with the HoT's own multipliers.
func hotTotal(s Spell, r *healRank, sh restoSheet, t map[Talent]int) float64 {
	ticks := float64(healSpells[s].ticks)
	if t[Splendor] > 0 && (s == Rejuv || s == Regrowth) {
		ticks += map[Spell]float64{Rejuv: 1, Regrowth: 2}[s]
	}
	mult := (1 + 0.02*float64(t[GoN])) * (1 + 0.02*float64(t[Genesis]))
	if s == Rejuv {
		mult *= 1 + 0.05*float64(t[ImpRejuv])
	}
	return ticks * (r.tick + rankCoef(r)*r.tickCoef*sh.HP) * mult
}

// rankCoef scales a rank learned before 20 down, 3.75% a level (the Classic rule the old model used).
func rankCoef(r *healRank) float64 {
	if r.learn < 20 {
		return 1 - float64(20-r.learn)*0.0375
	}
	return 1
}

// castOf is spell s cast at its highest trainer rank by a druid with sheet sh and talents t;
// wgTargets is how many players a Wild Growth heals. An unlearned spell is the zero castValue.
func castOf(s Spell, sh restoSheet, t map[Talent]int, wgTargets float64) castValue {
	gon := 1 + 0.02*float64(t[GoN])
	crit := critFactor(sh.CritPct)
	bloom := 0.0
	if t[Bloom] > 0 {
		bloom = sh.Spirit * crit // Bloom: 100% of Spirit, no talent multiplier, crits (EV-0274)
	}
	switch s {
	case SwiftmendSpell:
		if t[Swiftmend] == 0 {
			return castValue{}
		}
		// It heals one full total of the larger of the druid's Rejuvenation and Regrowth HoT.
		var best float64
		for _, h := range []Spell{Rejuv, Regrowth} {
			if r := trainerRank(h, sh.Level); r != nil {
				best = math.Max(best, hotTotal(h, r, sh, t))
			}
		}
		return castValue{Heal: best * crit, Mana: 0.2 * restoBaseMana[sh.Level], CastSec: 1.5}
	case WildGrowthSpell:
		r := trainerRank(s, sh.Level)
		if t[WildGrowth] == 0 || r == nil {
			return castValue{}
		}
		return castValue{Heal: wgTargets * hotTotal(s, r, sh, t) * crit, Mana: r.mana,
			CastSec: 3 - 0.1*float64(t[Naturalist])}
	}
	r := trainerRank(s, sh.Level)
	if r == nil {
		return castValue{}
	}
	switch s {
	case Rejuv:
		return castValue{Heal: hotTotal(s, r, sh, t) * crit, Bloom: bloom, Mana: r.mana, CastSec: 1.5}
	case Regrowth:
		// Improved Regrowth's crit reaches the direct heal and the ticks (EV-0274).
		c := critFactor(sh.CritPct + 10*float64(t[ImpRegrowth]))
		direct := (r.direct + rankCoef(r)*r.directCoef*sh.HP) * gon
		return castValue{Heal: (direct + hotTotal(s, r, sh, t)) * c, Bloom: bloom, Mana: r.mana, CastSec: 2}
	case HT:
		// Tranquil Spirit's cost cut isn't modelled: no sourced value (the logged build didn't take it).
		return castValue{Heal: (r.direct + rankCoef(r)*r.directCoef*sh.HP) * gon * crit, Mana: r.mana,
			CastSec: 3.5 - 0.1*float64(t[Naturalist])}
	}
	return castValue{}
}
