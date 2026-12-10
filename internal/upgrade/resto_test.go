package upgrade

import (
	"testing"
)

func TestRestoRejectsBadInput(t *testing.T) {
	in := DefaultRestoInputs(40, RestoProfiles["dungeon"])
	in.Mix = map[Spell]float64{}
	if _, err := ComputeResto(in); err == nil {
		t.Error("an empty mix should fail")
	}
	if _, err := ComputeResto(DefaultRestoInputs(9, RestoProfiles["dungeon"])); err == nil {
		t.Error("level 9 should fail")
	}
}
