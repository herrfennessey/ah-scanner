package upgrade

import "testing"

func TestCasterPower(t *testing.T) {
	// Simone's Cultivating Hammer in game: "healing done by up to 139 and damage done by up to 46".
	if got := CasterPower(22380, 65, 3); got["SPELL_HEALING_DONE"] != 139 || got["SPELL_DAMAGE_DONE"] != 46 {
		t.Errorf("Simone's Cultivating Hammer: %v", got)
	}
	if got := CasterPower(4122, 37, 2); got["SPELL_POWER"] != 30 { // Bookmaker's Scepter
		t.Errorf("Bookmaker's Scepter: %v", got)
	}
	if got := CasterPower(3210, 28, 2); got != nil {
		t.Errorf("a plain axe: %v", got)
	}
}

func TestSuffixDPSShare(t *testing.T) {
	// Brutal War Axe "of the Physician" deals 15.1 DPS in game against 20.5 listed (a two-hander).
	closeTo(t, "Brutal War Axe", 20.483225*SuffixDPSShare(3210, "b12911", "TWOHWEAPON"), 15.231116, 1e-4)
	closeTo(t, "one-hander", SuffixDPSShare(1, "b12911", "WEAPON"), 2.0/3, 1e-9)
	closeTo(t, "another suffix", SuffixDPSShare(3210, "b12688", "TWOHWEAPON"), 1, 0)
	closeTo(t, "armor", SuffixDPSShare(1, "b12911", "CHEST"), 1, 0)
	closeTo(t, "already reduced", SuffixDPSShare(4122, "b12911", "WEAPONMAINHAND"), 1, 0)
}
