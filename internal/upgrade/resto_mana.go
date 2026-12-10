package upgrade

// Mana in for the Restoration drink-time model (resto.go).

// spiritRegen is mana per second from Spirit outside the five-second rule: Spirit/4 up to 50 Spirit,
// 6.25 + Spirit/8 above (EV-0253, from the Blizzard profile API's mana_regen).
func spiritRegen(spirit float64) float64 {
	if spirit <= 50 {
		return spirit / 4
	}
	return 6.25 + spirit/8
}

// waterRate is mana per second from the best vendor water a druid of this level can drink.
func waterRate(level int) float64 {
	rate := 0.0
	for _, w := range restoWater {
		if w.level <= level {
			rate = w.mana / w.sec
		}
	}
	return rate
}

// innervateMana is the extra mana from uses self-Innervates: 20 s of five times the Spirit regen and
// MP5, all of it while casting (EV-0114; client 29166, learned at 40, 6 min cooldown). fNorm is the
// share of Spirit regen the druid gets anyway (the five-second rule and Reflection).
func innervateMana(sh restoSheet, fNorm, uses float64) float64 {
	if sh.Level < 40 {
		return 0
	}
	return uses * 20 * (spiritRegen(sh.Spirit)*(5-fNorm) + 4*sh.MP5/5)
}
