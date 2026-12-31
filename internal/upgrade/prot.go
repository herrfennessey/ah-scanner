package upgrade

import (
	"errors"
	"math"
	"strconv"
	"strings"
)

// The Protection paladin model weighs gear by damage and by staying alive:
//
//	utility = ln(damage per second) + Survival × ln(seconds to live)
//
// so with Survival 1, 1% longer alive is worth 1% more damage (the user's choice, 2026-12-30). A
// weight is a stat's slope over spell power's. Damage is Seal and Judgement of Fury, Consecration as
// mana allows, Holy Strike, Holy Shield, Retribution Aura and white hits, on every mob they reach.
// Survival is health against normal creatures' damage by level, after armor, avoidance, block and
// Seal of Fury's absorb.
//
// Holy Strike's weapon percent also scales its spell power, so its 42.9% is 14% at level 20.

// ProtProfile is a kind of content. All of it is assumption, not game fact.
type ProtProfile struct {
	Key, Name string
	Delta     int     // mob level − yours
	Targets   int     // mobs held at once
	HitMult   float64 // how much harder than a normal creature they hit
	BarSec    float64 // combat seconds a full mana bar has to last
	Survival  float64 // worth of 1% longer alive, in % damage
}

// ProtProfiles share their keys with CatProfiles (the page's Content selector).
var ProtProfiles = map[string]ProtProfile{
	"questing": {Key: "questing", Name: "Questing", Delta: 0, Targets: 3, HitMult: 1, BarSec: 90, Survival: 0.5},
	"dungeon":  {Key: "dungeon", Name: "Dungeon", Delta: 1, Targets: 4, HitMult: 2, BarSec: 120, Survival: 1},
	"boss":     {Key: "boss", Name: "Boss", Delta: 2, Targets: 1, HitMult: 5, BarSec: 180, Survival: 1},
}

// ProtInputs is the sheet (totals, percentages as shown) with or without a shield.
type ProtInputs struct {
	Level                       int
	AP, SP, Str, HP, Mana, MP5  float64
	Int                         float64 // for Champion of the Light, whose spell power the sheet leaves out
	MeleeCrit, SpellCrit        float64
	HitPct                      float64 // from gear; Precision is added here
	Dodge, Parry, Block         float64
	Armor, ShieldBlock, Defense float64 // ShieldBlock: the shield's own block value; Defense: from gear changes
	WeaponDPS, WeaponSpeed      float64
	Shield                      bool
	ShieldArmor                 float64 // the worn shield's own armor, taken off the sheet for a two-hander
	WornTwoHand                 bool    // the sheet is in a two-hander
	TwoHand                     bool    // weigh for a two-hander instead of a one-hander and shield
	Talents                     map[Talent]int
}

// ProtWeights are per point against +1 spell power (Crit, Hit, Dodge, Parry and BlockPct per 1%).
// ShieldBonus is what having a shield at all is worth, before its armor, block value and stats.
type ProtWeights struct {
	Str, Agi, Sta, Int, AP, MP5, WeaponDPS float64
	Crit, Hit, Dodge, Parry, BlockPct      float64
	Armor, Block, Defense, ShieldBonus     float64
	Hits                                   float64 // +1 swing a second at the same weapon DPS
	DPS, LiveSec, ConsUptime, BlockChance  float64
	Parts                                  map[string]float64 // DPS by source
}

func rankAt(ranks []protRank, level int) (protRank, bool) {
	var r protRank
	ok := false
	for _, x := range ranks {
		if x.learn <= level {
			r, ok = x, true
		}
	}
	return r, ok
}

// rankDamage is the flat damage of the best rank learned at a level; 0 if none is.
func rankDamage(ranks []protRank, level int) float64 {
	r, _ := rankAt(ranks, level)
	return r.dmg + r.perLevel*float64(max(0, min(level-r.learn, r.growth)))
}

// ShieldBlockValue is a shield's block value (quality 0–5); 0 outside the table.
func ShieldBlockValue(ilvl, quality int) float64 {
	row := strings.Fields(shieldBlock[max(0, min(quality-1, len(shieldBlock)-1))])
	if ilvl < 1 || ilvl > len(row) {
		return 0
	}
	v, _ := strconv.ParseFloat(row[ilvl-1], 64)
	return v
}

type protResult struct {
	dps, live, uptime, block float64
	parts                    map[string]float64
}

func protState(in ProtInputs, p ProtProfile) protResult {
	L, t := in.Level, in.Talents
	rank := func(k Talent) float64 { return float64(t[k]) }
	mobL := max(1, min(L+p.Delta, 63))
	n := float64(p.Targets)
	sp := in.SP + 0.12*rank(ChampionOfTheLight)*in.Int // EV-0266

	// Being hit (wowsims target.go: 0.2 points of everything per level of difference).
	up, def := 0.2*float64(p.Delta), 0.04*in.Defense
	pc := func(x float64) float64 { return clamp01(x / 100) }
	miss, dodge, parry := pc(5-up+def), pc(in.Dodge-up+def), pc(in.Parry-up+def)
	swings := n / mobSwing
	open := math.Max(0, 1-miss-dodge-parry) // the most that can be blocked
	hasShieldSpell := false
	hsRank, hsOK := rankAt(holyShieldRanks, L)
	var block, hsUp float64
	if in.Shield {
		hasShieldSpell = hsOK && t[HolyShieldTalent] > 0
		base := in.Block - up + def
		// Redoubt: 10% a swing taken for +6% a rank, 10 s or 5 blocks; the 5-block end is left out.
		redoubt := 6 * rank(Redoubt) * (1 - math.Pow(0.9, swings*10))
		block = math.Min(open, pc(base+redoubt))
		if hasShieldSpell { // +30% until 4 blocks or 10 s, every 10 s
			with := math.Min(open, pc(base+redoubt+30))
			hsUp = 0.4 / math.Max(0.4, swings*with)
			block = hsUp*with + (1-hsUp)*block
		}
	}
	blocks := swings * block
	crit := math.Min(pc(5+up-def), math.Max(0, open-block))

	// Hitting. Mobs are faced, so they parry too.
	tb := catTable(p.Delta)
	hit := (in.HitPct + rank(Precision)) / 100
	mMiss := math.Max(0, tb.miss-hit)
	mParry := []float64{0.05, 0.055, 0.06, 0.14}[max(0, min(p.Delta, 3))]
	land := 1 - mMiss - tb.dodge - mParry
	mc := clamp01(in.MeleeCrit/100 - tb.supp)
	jc := clamp01((in.MeleeCrit-2*rank(Conviction))/100 - tb.supp) // Conviction misses Judgement (EV-0249)
	sLand := 1 - math.Max(0, 0.04+0.01*float64(p.Delta)-hit)
	sCrit := sLand * (1 + 0.5*clamp01(in.SpellCrit/100))
	am := 1 - math.Min(0.75, mobArmor[mobL]/(mobArmor[mobL]+400+85*float64(L)))
	twoHander := in.TwoHand || !in.Shield && in.WornTwoHand
	norm := 2.4
	if twoHander {
		norm = 3.3
	}
	parts := map[string]float64{}
	// White swings, with Reckoning's extra ones (8% a rank per block, once per 1.5 s; 20% per crit taken).
	rate := 1/in.WeaponSpeed + rank(Reckoning)*(0.08*math.Min(blocks, 1/1.5)+0.2*swings*crit)
	critW := math.Min(mc, math.Max(0, land-tb.glance))
	parts["white"] = rate * (in.WeaponDPS + in.AP/14) * in.WeaponSpeed * am * (land - tb.glance - critW + tb.glance*tb.gMult + 2*critW)
	sealHit := 0.0
	if _, ok := rankAt(sealRanks, L); ok {
		sealHit = (rankDamage(sealRanks, L) + sealCoef*sp) * (1 + mc)
	}
	parts["seal"] = rate * land * sealHit
	judgeCD := 10 - rank(ImpJudgement)
	parts["judgement"] = (rankDamage(judgeRanks, L) + judgeCoef*sp) * (1 - mMiss) * (1 + jc) / judgeCD
	strikeCD := 10 - 4*rank(Shieldsworn)
	st, _ := rankAt(strikeRanks, L)
	parts["strike"] = st.pct * (in.WeaponDPS*in.WeaponSpeed + norm*in.AP/14 + rankDamage(strikeRanks, L) + strikeCoef*sp) *
		land * (1 + mc) * (1 + 0.2*rank(SacredArbiter)) / strikeCD
	if hasShieldSpell {
		hs := hsRank.dmg + holyShieldCoef*sp
		hsBlocks := math.Min(blocks, 0.4) // 4 charges a cast
		parts["shield"] = hsBlocks * hs * sLand
		if t[Shieldsworn] > 0 {
			parts["shield"] += hs * sCrit * land / strikeCD
		}
	}
	parts["aura"] = rankDamage(retAuraRanks, L) * swings * (1 - miss - dodge - parry)

	// Mana: what the bar, blocks and MP5 leave after the cheap spells goes into Consecration.
	uptime := 0.0
	if cons, ok := rankAt(consRanks, L); ok {
		seal, _ := rankAt(sealRanks, L)
		// Blessing of Wisdom is the one blessing the levelling guide keeps up; the sheet is unbuffed.
		income := in.Mana/p.BarSec + (in.MP5+rankDamage(wisdomRanks, L))/5
		if in.Shield {
			spec := 0.5 * rank(ShieldSpecialization) * shieldMana * in.Mana
			income += spec * blocks / (1 + 3*blocks) // once per 3 s
			if t[Shieldsworn] > 0 {
				income += spec * land / strikeCD
			}
		}
		cheap := 1 - 0.02*rank(Benediction)
		spend := (seal.cost/30 + judgeManaPct*protBaseMana[L]/judgeCD + st.cost/strikeCD) * cheap
		if hasShieldSpell {
			spend += hsRank.cost / 10 * cheap
		}
		// Sanctified Judgement: 33/66/100% chance of 20/40/60% of the seal's cost back.
		refund := []float64{0, 0.33 * 0.2, 0.66 * 0.4, 0.6}[max(0, min(t[SanctifiedJudgement], 3))]
		spend -= refund * seal.cost * cheap / judgeCD
		uptime = clamp01((income - spend) / (cons.cost * cheap / consSecs))
		parts["consecration"] = uptime * math.Min(n, consTargets) * (rankDamage(consRanks, L) + consCoef*sp) * sCrit
	}
	var dps float64
	for k := range parts {
		if twoHander { // Two-Handed Weapon Specialization: 2% a rank on all Physical and Holy damage (EV-0022)
			parts[k] *= 1 + 0.02*rank(TwoHandSpec)
		}
		dps += parts[k]
	}

	// Taking damage.
	taken := (1 - 0.04*rank(ImpRighteousFury)) * (1 - 0.02*rank(IronCreed)*math.Min(1, 6/strikeCD))
	arm := 1 - math.Min(0.75, in.Armor/(in.Armor+400+85*float64(mobL)))
	swing := mobDPS[mobL] * mobSwing * p.HitMult * arm * taken
	bv := math.Max(0, 0.05*in.Str-1) + in.ShieldBlock*(1+0.15*rank(ShieldSpecialization))
	perSwing := swing*(open-block+crit) + block*math.Max(0, swing-bv)
	inc := swings * perSwing
	if in.Shield {
		inc = math.Max(inc-parts["seal"], 0.1*inc) // Seal of Fury absorbs what it deals
	}
	return protResult{dps: dps, live: in.HP / math.Max(inc, 1e-6), uptime: uptime, block: block, parts: parts}
}

// Respec moves a sheet taken in one talent group to another: the passive talents the sheet holds.
// itemArmor is the worn items' own armor.
func (in *ProtInputs) Respec(from, to map[Talent]int, itemArmor float64) {
	diff := func(k Talent) float64 { return float64(to[k] - from[k]) }
	scale := func(v float64, k Talent) float64 {
		return v / (1 + 0.02*float64(from[k])) * (1 + 0.02*float64(to[k]))
	}
	str, intel := scale(in.Str, DivineStrength), scale(in.Int, DivineIntellect)
	in.AP += 2 * (str - in.Str)
	in.Mana += 15 * (intel - in.Int)
	in.SpellCrit += (intel - in.Int) * protSpellCritPerInt[max(0, min(in.Level, 60))]
	in.Str, in.Int = str, intel
	in.MeleeCrit += 2 * diff(Conviction)
	in.SpellCrit += 2 * diff(Conviction)
	in.Parry += diff(Deflection)
	in.Defense += 4 * diff(Anticipation)
	in.Armor += 0.02 * diff(Toughness) * itemArmor
}

// ComputeProt works out the weights for a sheet and a profile. With TwoHand a worn shield is taken off
// first; otherwise a sheet without a shield is valued as if it held one with no armor or block value.
func ComputeProt(in ProtInputs, p ProtProfile) (ProtWeights, error) {
	if in.Level < 10 || in.Level > 60 {
		return ProtWeights{}, errors.New("level must be 10–60")
	}
	if in.HP <= 0 || in.WeaponSpeed <= 0 {
		return ProtWeights{}, errors.New("no health or no weapon on the sheet")
	}
	if in.Talents == nil {
		in.Talents = DefaultProtTalents(in.Level)
	}
	tough := 1 + 0.02*float64(in.Talents[Toughness])
	if in.TwoHand {
		if in.Shield {
			in.Armor = math.Max(0, in.Armor-in.ShieldArmor*tough)
		}
		in.Shield, in.ShieldBlock, in.Block = false, 0, 0
		if !in.WornTwoHand {
			in.WeaponSpeed = 3.4 // a usual two-hander in place of the one-hander, at the same DPS
		}
	}
	worn := in
	if !in.TwoHand && !in.Shield {
		in.Shield, in.ShieldBlock, in.Block = true, 0, 5
		if in.WornTwoHand {
			in.WeaponSpeed = 2.6 // a usual one-hander in place of the two-hander, at the same DPS
		}
	}
	utility := func(x ProtInputs) float64 {
		r := protState(x, p)
		return math.Log(r.dps) + p.Survival*math.Log(r.live)
	}
	base := utility(in)
	slope := func(mod func(*ProtInputs), step float64) float64 {
		x := in
		mod(&x)
		return (utility(x) - base) / step
	}
	sp := slope(func(x *ProtInputs) { x.SP++ }, 1)
	if sp <= 0 {
		return ProtWeights{}, errors.New("spell power gains nothing on this sheet")
	}
	per := func(mod func(*ProtInputs), step float64) float64 {
		if v := slope(mod, step) / sp; math.Abs(v) > 1e-9 {
			return v
		}
		return 0
	}
	L := in.Level
	r := protState(in, p)
	w := ProtWeights{DPS: r.dps, LiveSec: r.live, ConsUptime: r.uptime, BlockChance: 100 * r.block, Parts: r.parts,
		AP: per(func(x *ProtInputs) { x.AP++ }, 1),
		Str: per(func(x *ProtInputs) {
			g := 1 + 0.02*float64(x.Talents[DivineStrength])
			x.Str += g
			x.AP += 2 * g
		}, 1),
		Agi:       per(func(x *ProtInputs) { x.MeleeCrit += protCritPerAgi[L]; x.Dodge += protCritPerAgi[L]; x.Armor += 2 }, 1),
		Sta:       per(func(x *ProtInputs) { x.HP += HealthPerStamina }, 1),
		MP5:       per(func(x *ProtInputs) { x.MP5++ }, 1),
		WeaponDPS: per(func(x *ProtInputs) { x.WeaponDPS++ }, 1),
		Hits:      per(func(x *ProtInputs) { x.WeaponSpeed = 1 / (1/x.WeaponSpeed + 0.01) }, 0.01),
		Crit:      per(func(x *ProtInputs) { x.MeleeCrit++; x.SpellCrit++ }, 1),
		Hit:       per(func(x *ProtInputs) { x.HitPct++ }, 1),
		Dodge:     per(func(x *ProtInputs) { x.Dodge++ }, 1),
		Parry:     per(func(x *ProtInputs) { x.Parry++ }, 1),
		BlockPct:  per(func(x *ProtInputs) { x.Block++ }, 1),
		Armor:     per(func(x *ProtInputs) { x.Armor += 10 * tough }, 10),
		Block:     per(func(x *ProtInputs) { x.ShieldBlock++ }, 1),
		Defense:   per(func(x *ProtInputs) { x.Defense++ }, 1),
		Int: per(func(x *ProtInputs) {
			g := 1 + 0.02*float64(x.Talents[DivineIntellect])
			x.Int += g
			x.Mana += 15 * g
			x.SpellCrit += g * protSpellCritPerInt[L]
		}, 1)}
	if in.TwoHand {
		return w, nil
	}
	// The shield itself: the sheet with a plain one against the same sheet without.
	bare, plain := worn, in
	if worn.Shield {
		plain.ShieldBlock = 0
		bare.Shield, bare.ShieldBlock, bare.Block = false, 0, 0
	}
	w.ShieldBonus = (utility(plain) - utility(bare)) / sp
	// Hits already scores the change from a two-hander's speed, so it comes off here.
	w.ShieldBonus -= w.Hits * (1/plain.WeaponSpeed - 1/bare.WeaponSpeed)
	return w, nil
}

// DefaultProtTalents is the talents bought by a level on the default levelling path.
func DefaultProtTalents(level int) map[Talent]int {
	t := map[Talent]int{}
	for k, levels := range protTalentOrder {
		for _, l := range levels {
			if l <= level {
				t[k]++
			}
		}
	}
	return t
}
