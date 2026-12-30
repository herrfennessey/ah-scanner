package upgrade

import (
	"strconv"
	"strings"
)

// CasterPower is the spell power or healing a caster weapon carries that neither its stats in the item
// API nor its stat slots state: 2 spell power, or 3.76 healing and a third of that as damage, per point
// of the level's first budget column (wowsims/forever EV-0112, matched to 150 in-game tooltips). Nil for
// any other item.
func CasterPower(id int64, ilvl, quality int) map[string]float64 {
	rows, ok := randProp[ilvl]
	if f := casterWeapons[id]; !ok || f&0x600 == 0 || quality < 2 {
		return nil
	}
	budget := rows[min(quality-2, 2)][0]
	if casterWeapons[id]&0x400 != 0 {
		healing := 37600 * budget / 10000
		return map[string]float64{"SPELL_HEALING_DONE": float64(healing), "SPELL_DAMAGE_DONE": float64(healing / 3)}
	}
	return map[string]float64{"SPELL_POWER": float64(2 * budget)}
}

// SuffixDPSShare is the share of its listed damage a weapon deals with a suffix: caster suffixes ("of the
// Sorcerer", "of the Physician"…) lower it to 2/3 on a one-hander and 29/39 on a two-hander (EV-0097,
// EV-0110); 1 for the rest and for weapons whose listed damage is already reduced.
func SuffixDPSShare(id int64, variant, invType string) float64 {
	if casterWeapons[id]&0x100 != 0 {
		return 1
	}
	for _, part := range strings.Split(variant, ",") {
		ids, ok := strings.CutPrefix(part, "b")
		if !ok {
			continue
		}
		for _, s := range strings.Split(ids, ":") {
			if n, _ := strconv.ParseInt(s, 10, 64); reducedDPS[n] {
				switch invType {
				case "WEAPON", "WEAPONMAINHAND", "WEAPONOFFHAND":
					return 2.0 / 3
				case "TWOHWEAPON":
					return 29.0 / 39
				}
			}
		}
	}
	return 1
}
