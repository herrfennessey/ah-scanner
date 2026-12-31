package upgrade

import (
	"math"
	"testing"
)

// protAt is a plausible sheet for a level, in a one-hander and shield.
func protAt(level int) ProtInputs {
	l := float64(level)
	return ProtInputs{Level: level, AP: 2*(20+1.6*l) + 2*l, SP: l / 2, Str: 20 + 1.6*l, HP: 10*l + 0.85*l*l, Mana: protBaseMana[level] + 15*l,
		MeleeCrit: 5, SpellCrit: 5, Dodge: 5, Parry: 5, Block: 5, Armor: 45 * l, ShieldBlock: math.Floor(l / 2), WeaponDPS: 5 + l/2,
		WeaponSpeed: 2.6, Shield: true, Talents: DefaultProtTalents(level)}
}

func closeTo(t *testing.T, what string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

// The level 60 hits EV-0262 measured: Seal of Fury 29 + 0.082 SP, Judgement 131.1 + 0.352, Holy Shield 181 + 0.065.
func TestProtRanksMatchTheLogs(t *testing.T) {
	closeTo(t, "seal", rankDamage(sealRanks, 60), 29, 1e-9)
	closeTo(t, "judgement", rankDamage(judgeRanks, 60), 131.1, 0.05)
	closeTo(t, "holy shield", rankDamage(holyShieldRanks, 60), 181, 1e-9)
	closeTo(t, "consecration", rankDamage(consRanks, 60), 39, 1e-9) // 96 + 216 over 8 ticks
	if rankDamage(consRanks, 19) != 0 || rankDamage(sealRanks, 9) != 0 {
		t.Error("an unlearned spell deals damage")
	}
}

func TestShieldBlockValue(t *testing.T) {
	for _, c := range []struct {
		ilvl, quality int
		want          float64
	}{{20, 1, 6}, {20, 2, 7}, {40, 3, 20}, {59, 4, 40}, {60, 4, 41}, {60, 5, 41}, {0, 2, 0}, {101, 2, 0}} {
		if got := ShieldBlockValue(c.ilvl, c.quality); got != c.want {
			t.Errorf("ilvl %d quality %d: %v, want %v", c.ilvl, c.quality, got, c.want)
		}
	}
}

// Spell power is the unit; every other useful stat is worth something, at every level and content.
func TestProtWeightsSane(t *testing.T) {
	for level := 10; level <= 60; level++ {
		for key, p := range ProtProfiles {
			w, err := ComputeProt(protAt(level), p)
			if err != nil {
				t.Fatalf("L%d %s: %v", level, key, err)
			}
			for name, v := range map[string]float64{"Str": w.Str, "Agi": w.Agi, "Sta": w.Sta, "AP": w.AP, "DPS": w.WeaponDPS,
				"Armor": w.Armor, "Block": w.Block, "Defense": w.Defense, "Crit": w.Crit, "Hit": w.Hit, "Dodge": w.Dodge,
				"Shield": w.ShieldBonus} {
				if !(v > 0) || v > 5000 {
					t.Errorf("L%d %s: %s = %v", level, key, name, v)
				}
			}
			if w.Int < 0 || w.MP5 < 0 {
				t.Errorf("L%d %s: Int %v MP5 %v", level, key, w.Int, w.MP5)
			}
		}
	}
}

func TestProtSurvivalSetting(t *testing.T) {
	p := ProtProfiles["dungeon"]
	base, _ := ComputeProt(protAt(40), p)
	p.Survival = 0
	none, _ := ComputeProt(protAt(40), p)
	if none.Sta != 0 || none.Armor != 0 {
		t.Errorf("survival 0: Stamina %v, armor %v, want 0", none.Sta, none.Armor)
	}
	p.Survival = 2
	more, _ := ComputeProt(protAt(40), p)
	if !(more.Sta > base.Sta) {
		t.Errorf("more survival should raise Stamina: %v, was %v", more.Sta, base.Sta)
	}
}

// Consecration hits every mob, so spell power is worth more against Strength on a pack than on a boss.
func TestProtSpellPowerLikesPacks(t *testing.T) {
	pack, boss := ProtProfiles["dungeon"], ProtProfiles["boss"]
	pack.Survival, boss.Survival = 0, 0
	a, _ := ComputeProt(protAt(40), pack)
	b, _ := ComputeProt(protAt(40), boss)
	if !(a.Str < b.Str) {
		t.Errorf("Strength per spell power: pack %v, boss %v", a.Str, b.Str)
	}
}

// Mana only matters while Consecration isn't kept up all the time.
func TestProtManaWorthNothingWhenSpare(t *testing.T) {
	in := protAt(40)
	in.Mana = 1e6
	p := ProtProfiles["dungeon"]
	p.Survival = 0
	w, _ := ComputeProt(in, p)
	if w.MP5 != 0 || w.ConsUptime != 1 {
		t.Errorf("MP5 %v at uptime %v, want 0 at 1", w.MP5, w.ConsUptime)
	}
	in.Mana = 500
	if w, _ = ComputeProt(in, p); !(w.MP5 > 0) || w.ConsUptime >= 1 {
		t.Errorf("short of mana: MP5 %v, uptime %v", w.MP5, w.ConsUptime)
	}
}

func TestProtInputErrors(t *testing.T) {
	for _, level := range []int{0, 9, 61} {
		in := protAt(40)
		in.Level = level
		if _, err := ComputeProt(in, ProtProfiles["dungeon"]); err == nil {
			t.Errorf("level %d should fail", level)
		}
	}
	in := protAt(40)
	in.HP = 0
	if _, err := ComputeProt(in, ProtProfiles["dungeon"]); err == nil {
		t.Error("no health should fail")
	}
}

func TestPaladinProficiencies(t *testing.T) {
	for _, c := range []struct {
		class, sub int
		ok         bool
		level      int
	}{{4, 4, true, 40}, {4, 3, true, 0}, {4, 6, true, 0}, {4, 7, true, 0}, {4, 8, false, 0}, {2, 7, true, 0}, {2, 6, true, 20},
		{2, 10, false, 0}, {2, 15, false, 0}, {2, 13, false, 0}} {
		if got := Usable("Paladin", c.class, c.sub); got != c.ok {
			t.Errorf("Usable(%d,%d) = %v", c.class, c.sub, got)
		}
		if got := ProficiencyLevel("Paladin", c.class, c.sub); c.ok && got != c.level {
			t.Errorf("ProficiencyLevel(%d,%d) = %d, want %d", c.class, c.sub, got, c.level)
		}
	}
	if Usable("Druid", 4, 6) || !Usable("Druid", 2, 10) || Usable("Mage", 4, 1) {
		t.Error("druid or unknown class proficiencies wrong")
	}
}

var pairW = map[string]float64{"DPS": 1, "SPELL_POWER": 1, "ARMOR": 0.1, "BLOCK_VALUE": 1}

func pairCands() []Item {
	return []Item{
		{ID: 1, InvType: "WEAPONMAINHAND", DPS: 18, Price: 10000},
		{ID: 2, InvType: "SHIELD", Armor: 100, Block: 5, Price: 10000},
		{ID: 3, InvType: "HOLDABLE", Stats: map[string]float64{"SPELL_POWER": 50}, Price: 10000},
		{ID: 4, InvType: "TWOHWEAPON", DPS: 22, Price: 10000}}
}

// In a two-hander, one-handers and shields are offered together, at both prices.
func TestFindPairsForTwoHanders(t *testing.T) {
	eq := map[string][]Item{"MAIN_HAND": {{ID: 9, InvType: "TWOHWEAPON", DPS: 20}}}
	rows := Find(eq, pairCands(), pairW, Options{Level: 60, NeedShield: true, ShieldBonus: 7})
	got := map[int64]Row{}
	for _, r := range rows {
		got[r.Item.ID] = r
	}
	// 18 + (10 + 5) + 7 - 20 = 20
	for id, with := range map[int64]int64{1: 2, 2: 1} {
		r := got[id]
		if r.With == nil || r.With.ID != with || r.Gain != 20 || r.PerGold != 10 {
			t.Errorf("item %d: %+v", id, r)
		}
	}
	if _, ok := got[3]; ok {
		t.Error("an off-hand can't tank")
	}
	if _, ok := got[4]; ok {
		t.Error("a two-hander listed for a one-hander and shield")
	}
	if rows = Find(eq, pairCands(), pairW, Options{Level: 60, NeedShield: true, ShieldBonus: 7, MaxPrice: 15000}); len(rows) != 0 {
		t.Errorf("the max price covers the pair: %+v", rows)
	}
	// Other specs keep skipping off-hands while in a two-hander.
	for _, r := range Find(eq, pairCands(), pairW, Options{Level: 60, MinGain: -100}) {
		if r.With != nil || r.Slot == "OFF_HAND" {
			t.Errorf("unexpected row %+v", r)
		}
	}
}

// Picking a two-hander lists no one-handers or shields, and doesn't hold a worn shield against it.
func TestFindTwoHand(t *testing.T) {
	for _, eq := range []map[string][]Item{
		{"MAIN_HAND": {{InvType: "TWOHWEAPON", DPS: 20}}},
		{"MAIN_HAND": {{InvType: "WEAPON", DPS: 20}}, "OFF_HAND": {{InvType: "SHIELD", Armor: 500, Block: 9, Stats: map[string]float64{"STAMINA": 3}}}}} {
		rows := Find(eq, pairCands(), pairW, Options{Level: 60, TwoHand: true, HealthPerSt: 15, MinGain: -100})
		if len(rows) != 1 || rows[0].Item.ID != 4 || rows[0].Gain != 2 {
			t.Errorf("%+v", rows)
		} else if len(eq["OFF_HAND"]) > 0 && rows[0].Health != -45 {
			t.Errorf("the shield's Stamina is still lost: %v", rows[0].Health)
		}
	}
}

// The page's linear weapon score against the whole model with each weapon swapped in, on a real level 15
// sheet: Seal of Fury hits as hard from a fast weapon as from a slow one.
func TestProtWeaponScoreMatchesTheModel(t *testing.T) {
	in := ProtInputs{Level: 15, AP: 103, SP: 11, Str: 39, Int: 29, HP: 511, Mana: 437, MeleeCrit: 4.45, SpellCrit: 4.9, Dodge: 4.37, Parry: 4.8,
		Block: 4.8, Armor: 912, ShieldBlock: 6, WeaponDPS: 5.526, WeaponSpeed: 1.9, Shield: true,
		Talents: map[Talent]int{Benediction: 5, ImpJudgement: 2, SanctifiedJudgement: 2}}
	p := ProtProfiles["dungeon"]
	w, err := ComputeProt(in, p)
	if err != nil {
		t.Fatal(err)
	}
	weights := map[string]float64{"DPS": w.WeaponDPS, "HITS": w.Hits, "SPELL_POWER": 1}
	utility := func(x ProtInputs) float64 { r := protState(x, p); return math.Log(r.dps) + p.Survival*math.Log(r.live) }
	more := in
	more.SP++
	unit := utility(more) - utility(in)
	worn := Item{DPS: 5.526, Speed: 1.9, Stats: map[string]float64{"SPELL_POWER": 10}}
	for _, c := range []Item{{DPS: 7.3, Speed: 2.4}, {DPS: 7.2, Speed: 2.5}, {DPS: 8.7, Speed: 2.3}, {DPS: 6.3, Speed: 1.9}, {DPS: 5.4, Speed: 2.5}} {
		x := in
		x.WeaponDPS, x.WeaponSpeed, x.SP = c.DPS, c.Speed, in.SP-10
		exact := (utility(x) - utility(in)) / unit
		closeTo(t, "gain", Score(c, weights)-Score(worn, weights), exact, 3)
	}
}

// Swapping a slow two-hander for a one-hander and a plain shield: the speed counts once, in Hits, and not
// again in the shield bonus.
func TestProtPairCountsSpeedOnce(t *testing.T) {
	in := ProtInputs{Level: 15, AP: 103, SP: 11, Str: 39, Int: 29, HP: 511, Mana: 437, MeleeCrit: 4.45, SpellCrit: 4.9, Dodge: 4.37, Parry: 4.8,
		Armor: 912, WeaponDPS: 8, WeaponSpeed: 3.6, WornTwoHand: true,
		Talents: map[Talent]int{Benediction: 5, ImpJudgement: 2, SanctifiedJudgement: 2}}
	for name, p := range ProtProfiles {
		w, err := ComputeProt(in, p)
		if err != nil {
			t.Fatal(err)
		}
		utility := func(x ProtInputs) float64 { r := protState(x, p); return math.Log(r.dps) + p.Survival*math.Log(r.live) }
		pair := in
		pair.WeaponSpeed, pair.Shield, pair.Block = 2.6, true, 5
		more := pair
		more.SP++
		exact := (utility(pair) - utility(in)) / (utility(more) - utility(pair))
		weights := map[string]float64{"DPS": w.WeaponDPS, "HITS": w.Hits}
		got := Score(Item{DPS: 8, Speed: 2.6}, weights) - Score(Item{DPS: 8, Speed: 3.6}, weights) + w.ShieldBonus
		closeTo(t, name, got, exact, 0.2)
	}
}

// Without a shield: no Holy Shield, blocking or absorb, and nothing to gain from block stats.
func TestProtTwoHand(t *testing.T) {
	for _, level := range []int{12, 24, 45, 60} {
		in := protAt(level)
		in.TwoHand = true
		w, err := ComputeProt(in, ProtProfiles["questing"])
		if err != nil {
			t.Fatal(err)
		}
		if w.Block != 0 || w.BlockPct != 0 || w.ShieldBonus != 0 || w.BlockChance != 0 || w.Parts["shield"] != 0 {
			t.Errorf("L%d still blocks: %+v", level, w)
		}
		if w.WeaponDPS <= 0 || w.Str <= 0 || w.Sta <= 0 {
			t.Errorf("L%d: %+v", level, w)
		}
		in.Talents[TwoHandSpec] = 3
		if s, _ := ComputeProt(in, ProtProfiles["questing"]); math.Abs(s.DPS/w.DPS-1.06) > 1e-9 {
			t.Errorf("L%d: Two-Handed Weapon Specialization gives %v", level, s.DPS/w.DPS)
		}
	}
}

// A first shield brings its bonus.
func TestFindShieldBonus(t *testing.T) {
	eq := map[string][]Item{"MAIN_HAND": {{InvType: "WEAPON", DPS: 10}}, "OFF_HAND": {{InvType: "SHIELD", Armor: 50, Block: 5}}}
	o := Options{Level: 60, NeedShield: true, ShieldBonus: 7, MinGain: -100}
	for _, r := range Find(eq, pairCands(), pairW, o) {
		if want := map[int64]float64{1: 8, 2: 5}[r.Item.ID]; r.Gain != want {
			t.Errorf("item %d: gain %v, want %v", r.Item.ID, r.Gain, want)
		}
	}
	delete(eq, "OFF_HAND")
	for _, r := range Find(eq, pairCands(), pairW, o) {
		if r.Item.ID == 2 && r.Gain != 22 {
			t.Errorf("first shield: gain %v, want 22", r.Gain)
		}
	}
}

// Sanctified Judgement is a 33/66/100% chance of 20/40/60% of the seal's cost, after Benediction's cut.
func TestProtSanctifiedJudgementRefund(t *testing.T) {
	p := ProtProfiles["dungeon"]
	uptime := func(rank int) float64 {
		in := protAt(25)
		in.Talents = map[Talent]int{Benediction: 5, SanctifiedJudgement: rank}
		return protState(in, p).uptime
	}
	full := uptime(3) - uptime(0)
	// 60 mana seal at 90%, every 10 s, against Consecration's 135 at 90% over 8 s.
	closeTo(t, "rank 3", full, 0.6*60*0.9/10/(135*0.9/8), 1e-9)
	closeTo(t, "rank 1 share", (uptime(1)-uptime(0))/full, 0.33*0.2/0.6, 1e-9)
	closeTo(t, "rank 2 share", (uptime(2)-uptime(0))/full, 0.66*0.4/0.6, 1e-9)
}

// Reckoning also answers crits taken (20% a rank), so it swings for a paladin who can't block.
func TestProtReckoningOnCrits(t *testing.T) {
	in := protAt(50)
	in.Shield = false
	in.Talents = map[Talent]int{}
	p := ProtProfiles["dungeon"]
	none := protState(in, p).parts["white"]
	in.Talents[Reckoning] = 5
	// 4 mobs every 2 s, 5.2% crits a level up: 0.104 more swings a second on top of 1/2.6.
	closeTo(t, "white hits", protState(in, p).parts["white"]/none, 1+0.104*2.6, 1e-9)
}

func TestProtBlessingOfWisdom(t *testing.T) {
	for level, want := range map[int]float64{13: 0, 14: 12, 24: 18, 53: 30, 60: 40} {
		closeTo(t, "blessing", rankDamage(wisdomRanks, level), want, 0)
	}
	in := protAt(25)
	in.Talents = map[Talent]int{}
	in.Mana, in.Shield = 5000, false
	// 5000 mana over 120 s and 18 every 5 s, less seal, judgement and strike.
	spend := 60.0/30 + 0.06*protBaseMana[25]/10 + 12.0/10
	p := ProtProfiles["dungeon"]
	p.BarSec = 1000
	closeTo(t, "uptime", protState(in, p).uptime, (5000.0/1000+18.0/5-spend)/(135.0/8), 1e-9)
}

// Holy Shield's 30% lasts 4 blocks: a pack uses them up before the 10 s are over, one mob doesn't.
func TestProtHolyShieldCharges(t *testing.T) {
	in := protAt(60)
	in.Talents = map[Talent]int{HolyShieldTalent: 1}
	in.Block = 40
	p := ProtProfile{Targets: 4, HitMult: 1, BarSec: 90}
	// 2 swings a second at 70% block: 1.4 blocks a second, so 4 charges cover 0.4/1.4 of the time.
	closeTo(t, "pack", protState(in, p).block, 0.4+0.3*0.4/1.4, 1e-9)
	p.Targets = 1 // 0.35 blocks a second: up all the time
	closeTo(t, "one mob", protState(in, p).block, 0.7, 1e-9)
}

// Champion of the Light turns Intellect into spell damage, Divine Strength raises Strength from gear.
func TestProtStatTalents(t *testing.T) {
	p := ProtProfiles["dungeon"]
	in := protAt(12) // no Consecration yet: mana is worth nothing
	in.SpellCrit, in.Int = 0, 100
	in.Talents = map[Talent]int{}
	base, _ := ComputeProt(in, p)
	in.Talents[DivineStrength], in.Talents[ChampionOfTheLight] = 5, 5
	w, _ := ComputeProt(in, p)
	closeTo(t, "Intellect", w.Int-base.Int, 0.6, 1e-3)
	in.Talents[ChampionOfTheLight] = 0
	w, _ = ComputeProt(in, p)
	closeTo(t, "Strength", w.Str/base.Str, 1.1, 1e-3)
}

// A two-hander's talent is lost with it, so it lowers what changing to a shield is worth.
func TestProtShieldBonusCountsLostTwoHandTalent(t *testing.T) {
	in := protAt(24)
	in.Shield, in.ShieldBlock, in.Block, in.WeaponSpeed, in.WornTwoHand = false, 0, 0, 2.7, true // a fast one
	a, _ := ComputeProt(in, ProtProfiles["dungeon"])
	in.Talents[TwoHandSpec] = 3
	b, _ := ComputeProt(in, ProtProfiles["dungeon"])
	if !(b.ShieldBonus < a.ShieldBonus) {
		t.Errorf("shield bonus %v with the talent, %v without", b.ShieldBonus, a.ShieldBonus)
	}
}

// A worn two-hander keeps its own speed, however fast; only a one-hander is swapped for a usual two-hander.
func TestProtFastTwoHanderKeepsItsSpeed(t *testing.T) {
	in := protAt(24)
	in.Shield, in.ShieldBlock, in.Block, in.TwoHand, in.WornTwoHand = false, 0, 0, true, true
	in.WeaponSpeed = 2.7
	w, _ := ComputeProt(in, ProtProfiles["questing"])
	closeTo(t, "white hits", w.Parts["white"], protState(in, ProtProfiles["questing"]).parts["white"], 1e-9)
	closeTo(t, "seal", w.Parts["seal"], protState(in, ProtProfiles["questing"]).parts["seal"], 1e-9)
}

func TestProtRespec(t *testing.T) {
	in := ProtInputs{Level: 60, Str: 110, Int: 100, AP: 300, Mana: 3000, MeleeCrit: 11, SpellCrit: 8, Parry: 10, Armor: 2000}
	in.Respec(map[Talent]int{DivineStrength: 5, Conviction: 3, Deflection: 5}, map[Talent]int{DivineIntellect: 5, Toughness: 5, Anticipation: 5}, 1500)
	for what, v := range map[string][2]float64{"Strength": {in.Str, 100}, "Intellect": {in.Int, 110}, "AP": {in.AP, 280}, "mana": {in.Mana, 3150},
		"crit": {in.MeleeCrit, 5}, "spell crit": {in.SpellCrit, 2.167}, "parry": {in.Parry, 5}, "defense": {in.Defense, 20}, "armor": {in.Armor, 2150}} {
		closeTo(t, what, v[0], v[1], 1e-9)
	}
}
