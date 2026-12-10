package upgrade

import (
	"errors"
	"math"
)

// The Restoration model weighs gear one of two ways, by profile (the user's choice, 2026-12-10):
//
//   - "drink" (levelling dungeons): by the drinking it saves. A pull needs a fixed amount of healing
//     (the profile's casts a minute at the character's real sheet); a better sheet heals it in fewer
//     casts (healing power, crit, Bloom) or gets more mana back during the pull, the gap after it and
//     the drink (Spirit, MP5, Innervate). What's still missing is drunk at the level's water.
//   - "throughput" (dungeons at 60, where drinking between pulls is expected): by the healing a pull
//     gets out of the druid, min(casts there's time for, casts the mana pays for) × useful healing
//     per cast, summed over pulls of several lengths. Mana stats count once a pull runs the bar dry.
//
// Each weight is what a gear point gains over what +1 healing power gains.

// Profile is a kind of dungeon. Mix is shares of casts (Wild Growth is only cast on Clearcasting,
// so it's never in it). Everything here is an assumption, not a game fact: see RestoProfiles.
type Profile struct {
	Key, Name string
	Mode      string    // "drink" or "throughput"
	PullSec   float64   // drink: combat seconds per pull
	GapSec    float64   // seconds between pulls: walking and looting (drink), plus drinking (throughput)
	PullSecs  []float64 // throughput: the pull lengths summed over
	CPM       float64   // casts a minute a pull calls for (drink) or the druid keeps up (throughput)
	Mix       map[Spell]float64
	WGTargets float64 // players a free Wild Growth heals usefully
	FSR       float64 // share of a pull spent inside the five-second rule
	BloomEff  float64 // share of Bloom healing that lands on missing health
	Useful    float64 // share of spell healing that does (overheal is the rest)
}

// RestoProfiles: levelling dungeons never run the druid out of mana (the user's report, 2026-12-10).
// At 60, pulls run 30 s to 3 min, evenly, at a cast every 5 s: steady dungeon healing whose longest
// pulls run the bar dry. The weights at 60 hang on these two numbers (at 20 casts a minute Spirit
// reads 3.7, at 12 it reads 1.1 on a pre-raid sheet); 12 lands Spirit and MP5 near SixtySim's
// 2-minute weights. All of it is round assumptions, not game facts.
var RestoProfiles = map[string]Profile{
	"leveling": {Key: "leveling", Name: "Levelling dungeons", Mode: "drink", PullSec: 30, GapSec: 25, CPM: 8,
		Mix: map[Spell]float64{Rejuv: 45, Regrowth: 40, SwiftmendSpell: 15}, WGTargets: 3, FSR: 0.7,
		BloomEff: 0.5, Useful: 0.8},
	"dungeon60": {Key: "dungeon60", Name: "Dungeons at 60", Mode: "throughput", PullSecs: []float64{30, 45, 60, 75, 90, 105, 120, 135, 150, 165, 180},
		GapSec: 60, CPM: 12, Mix: map[Spell]float64{Rejuv: 40, Regrowth: 45, SwiftmendSpell: 15}, WGTargets: 3.5, FSR: 0.9,
		BloomEff: 0.5, Useful: 0.8},
}

// RestoProfileFor is the profile for a character's level.
func RestoProfileFor(level int) Profile {
	if level >= 60 {
		return RestoProfiles["dungeon60"]
	}
	return RestoProfiles["leveling"]
}

// RestoInputs is the character sheet (totals after talents and buffs) and its talents.
type RestoInputs struct {
	Level                int
	Int, Spirit, HP, MP5 float64
	CritPct              float64 // sheet spell crit %
	ManaOverride         float64 // max mana from the sheet; below base mana = calculate it
	Talents              map[Talent]int
}

// RestoWeights are per gear point relative to +1 healing power (Crit per 1%). DrinkSec (drink) is the
// seconds per pull spent drinking now (negative: mana to spare). ManaLastsSec (throughput) is how long
// the bar lasts at the profile's cast rate, Innervate included; -1 = it never runs out. Per10 is what
// +10 gear points ("crit": +1%) gain: seconds of drinking saved per pull (drink) or % more healing
// over the pulls (throughput).
type RestoWeights struct {
	HP, Spirit, MP5, Int, Crit float64
	DrinkSec, ManaLastsSec     float64
	MaxMana                    float64
	Per10                      map[string]float64
}

// mixMeans is the mix's useful healing per paid cast (Bloom included), its mean cost and its
// Clearcasting procs per cast (Omen of Clarity: 2 a minute rolled at the cast time, EV-0020).
func mixMeans(sh restoSheet, t map[Talent]int, p Profile) (heal, mana, procs float64) {
	var sum float64
	for s, w := range p.Mix {
		c := castOf(s, sh, t, p.WGTargets)
		if w <= 0 || s == WildGrowthSpell || c.Mana == 0 {
			continue
		}
		sum += w
		heal += w * (p.Useful*c.Heal + p.BloomEff*c.Bloom)
		mana += w * c.Mana
		procs += w * 2 * c.CastSec / 60
	}
	if sum == 0 {
		return 0, 0, 0
	}
	return heal / sum, mana / sum, procs / sum
}

// pullParts are a sheet's per-pull rates: useful healing per paid cast with its free Clearcasting
// casts folded in, mean cost, mana/s back while healing, and the share of Spirit regen kept.
func pullParts(sh restoSheet, t map[Talent]int, p Profile) (perCast, cost, inRate, fNorm float64) {
	E, C, q := mixMeans(sh, t, p)
	free := E // a Clearcasting proc pays for a cast of the mix, or a Wild Growth once talented
	if wg := castOf(WildGrowthSpell, sh, t, p.WGTargets); wg.Heal > 0 {
		free = p.Useful * wg.Heal
	}
	fNorm = p.FSR*reflectionShare[min(max(t[Reflection], 0), 3)] + (1 - p.FSR)
	return E + q*free, C, spiritRegen(sh.Spirit)*fNorm + sh.MP5/5, fNorm
}

// drinkSec is the seconds per pull spent drinking for a pull that needs `need` healing. Unclamped,
// so spare mana counts as shorter drinks later, at surplusRate (the real sheet's drinking rate: a
// perturbed sheet's would let more Spirit shrink the credit).
func drinkSec(sh restoSheet, t map[Talent]int, p Profile, need, surplusRate float64) float64 {
	perCast, C, inRate, fNorm := pullParts(sh, t, p)
	rate := waterRate(sh.Level) + spiritRegen(sh.Spirit) + sh.MP5/5
	def := need/perCast*C - inRate*p.PullSec - p.GapSec*(spiritRegen(sh.Spirit)+sh.MP5/5)
	uses := (p.PullSec + p.GapSec + math.Max(def/rate, 0)) / 360 // Innervate as its cooldown allows
	net := def - innervateMana(sh, fNorm, uses)
	if net < 0 {
		return net / surplusRate
	}
	return net / rate
}

// innervateUses is the share of an Innervate a pull of secs gets: its 6 min cooldown runs through
// the pull and the time to the next one.
func innervateUses(p Profile, secs float64) float64 { return math.Min(1, (secs+p.GapSec)/360) }

// pullHealing is the useful healing over the profile's pulls: each pull casts as often as the profile
// says until the bar (with one Innervate) runs dry.
func pullHealing(sh restoSheet, t map[Talent]int, p Profile) float64 {
	perCast, C, inRate, fNorm := pullParts(sh, t, p)
	var h float64
	for _, secs := range p.PullSecs {
		mana := sh.MaxMana + inRate*secs + innervateMana(sh, fNorm, innervateUses(p, secs))
		h += math.Min(p.CPM*secs/60, mana/C) * perCast
	}
	return h
}

// manaLasts is how long the bar lasts at the profile's cast rate; -1 if it never runs out.
func manaLasts(sh restoSheet, t map[Talent]int, p Profile) float64 {
	_, C, inRate, fNorm := pullParts(sh, t, p)
	net := p.CPM/60*C - inRate
	if net <= 0 {
		return -1
	}
	return (sh.MaxMana + innervateMana(sh, fNorm, innervateUses(p, p.PullSecs[len(p.PullSecs)-1]))) / net
}

// ComputeResto works out the weights for a sheet and a profile. It fails on a level outside 10–60
// or a mix with no learned heal.
func ComputeResto(in RestoInputs, p Profile) (RestoWeights, error) {
	L := in.Level
	if L < 10 || L > 60 {
		return RestoWeights{}, errors.New("level must be 10–60")
	}
	t := in.Talents
	if t == nil {
		t = DefaultTalents(L)
	}
	maxMana := in.ManaOverride
	// Max mana is never below base mana: a smaller sheet value isn't a mana pool (missing, or the
	// energy or rage of a form), so calculate it instead.
	if maxMana < restoBaseMana[L] {
		maxMana = restoBaseMana[L] + math.Min(in.Int, 20) + 15*math.Max(in.Int-20, 0)
	}
	sh := restoSheet{Level: L, Int: in.Int, Spirit: in.Spirit, HP: in.HP, MP5: in.MP5, CritPct: in.CritPct, MaxMana: maxMana}
	E, _, _ := mixMeans(sh, t, p)
	if E <= 0 {
		return RestoWeights{}, errors.New("no learned heal in the mix")
	}
	// gain is what a sheet is worth, higher is better.
	need := p.CPM * p.PullSec / 60 * E // drink: the healing a pull needs, fixed at the real sheet
	surplusRate := waterRate(L) + spiritRegen(sh.Spirit) + sh.MP5/5
	gain := func(s restoSheet) float64 { return -drinkSec(s, t, p, need, surplusRate) }
	if p.Mode == "throughput" {
		gain = func(s restoSheet) float64 { return pullHealing(s, t, p) }
	}

	// Gear points to the sheet: Heart of the Wild and Living Spirit multiply gear Intellect and Spirit.
	gInt, gSpi := 1+0.02*float64(t[HotW]), 1+0.05*float64(t[LivingSpirit])
	bump := map[string]func(s *restoSheet, d float64){
		"hp":     func(s *restoSheet, d float64) { s.HP += d },
		"mp5":    func(s *restoSheet, d float64) { s.MP5 += d },
		"spirit": func(s *restoSheet, d float64) { s.Spirit += d * gSpi },
		"int": func(s *restoSheet, d float64) {
			s.Int += d * gInt
			s.MaxMana += 15 * d * gInt
			s.CritPct += d * gInt / restoIPC[L]
		},
		"crit": func(s *restoSheet, d float64) { s.CritPct += d },
	}
	slope := map[string]float64{} // gain per point (crit: per 1%), by central differences
	for k, f := range bump {
		d := 1.0
		if k == "crit" {
			d = 0.1
		}
		lo, hi := sh, sh
		f(&lo, -d)
		f(&hi, d)
		slope[k] = (gain(hi) - gain(lo)) / (2 * d)
	}
	if slope["hp"] <= 0 {
		return RestoWeights{}, errors.New("healing power gains nothing on this sheet")
	}
	w := RestoWeights{HP: 1, Spirit: slope["spirit"] / slope["hp"], MP5: slope["mp5"] / slope["hp"],
		Int: slope["int"] / slope["hp"], Crit: slope["crit"] / slope["hp"], MaxMana: maxMana, Per10: map[string]float64{}}
	scale := 10.0 // drink: seconds saved per +10
	if p.Mode == "throughput" {
		w.ManaLastsSec = manaLasts(sh, t, p)
		scale = 10 * 100 / gain(sh) // % more healing per +10
	} else {
		w.DrinkSec = drinkSec(sh, t, p, need, surplusRate)
	}
	for k, v := range slope {
		if k == "crit" {
			w.Per10[k] = v * scale / 10
		} else {
			w.Per10[k] = v * scale
		}
	}
	return w, nil
}

// DefaultTalents is the talents a druid of this level has on the default levelling path, for a
// character without Restoration talents on the armory.
func DefaultTalents(level int) map[Talent]int {
	t := map[Talent]int{}
	for k, levels := range restoTalentOrder {
		for _, l := range levels {
			if l <= level {
				t[k]++
			}
		}
	}
	return t
}
