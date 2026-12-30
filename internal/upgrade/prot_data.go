package upgrade

// Tables for the Protection paladin model (prot.go). Spell ranks and coefficients are the game files'
// as read by wowsims/forever (sim/core/spelldata/spells_auto_gen.go, build 1.60.1.71309, which holds
// the 2026-12-05 hotfix: guides older than it quote 10%, 42.9% and 8% for Seal of Fury, Judgement of
// Fury and Holy Shield). Update them here when Forever patches.

// protCritPerAgi and protSpellCritPerInt are % crit per point by level (index = level), protBaseMana
// the class's mana: the client's PlayerExpectedStat, class 2, build 1.60.1.71309. Dodge per Agility
// equals crit per Agility (wowsims base_stats.go).
var (
	protCritPerAgi = [61]float64{0,
		0.2150, 0.2048, 0.2048, 0.1955, 0.1955, 0.1870, 0.1870, 0.1792, 0.1792, 0.1720, 0.1720, 0.1654, 0.1536, 0.1536, 0.1433,
		0.1433, 0.1387, 0.1303, 0.1303, 0.1229, 0.1194, 0.1194, 0.1132, 0.1103, 0.1075, 0.1049, 0.1024, 0.1000, 0.0977, 0.0935,
		0.0915, 0.0915, 0.0878, 0.0860, 0.0827, 0.0811, 0.0811, 0.0782, 0.0768, 0.0741, 0.0729, 0.0729, 0.0705, 0.0694, 0.0672,
		0.0662, 0.0652, 0.0632, 0.0623, 0.0606, 0.0597, 0.0589, 0.0573, 0.0566, 0.0551, 0.0544, 0.0538, 0.0524, 0.0518, 0.0506}
	protSpellCritPerInt = [61]float64{0,
		0.0750, 0.0714, 0.0714, 0.0682, 0.0682, 0.0652, 0.0625, 0.0625, 0.0600, 0.0600, 0.0577, 0.0556, 0.0536, 0.0517, 0.0484,
		0.0484, 0.0469, 0.0441, 0.0441, 0.0417, 0.0405, 0.0395, 0.0385, 0.0375, 0.0357, 0.0349, 0.0349, 0.0333, 0.0326, 0.0313,
		0.0306, 0.0300, 0.0294, 0.0288, 0.0278, 0.0273, 0.0268, 0.0259, 0.0254, 0.0246, 0.0242, 0.0238, 0.0231, 0.0231, 0.0224,
		0.0221, 0.0214, 0.0208, 0.0205, 0.0200, 0.0197, 0.0195, 0.0190, 0.0188, 0.0183, 0.0181, 0.0179, 0.0172, 0.0170, 0.0167}
	protBaseMana = [61]float64{0,
		60, 64, 84, 90, 112, 120, 129, 154, 165, 192, 205, 219, 249, 265, 282, 315, 334, 354, 390, 412,
		435, 459, 499, 525, 552, 579, 621, 648, 675, 702, 729, 756, 798, 825, 852, 879, 906, 933, 960, 987,
		1014, 1041, 1068, 1110, 1137, 1164, 1176, 1203, 1230, 1257, 1284, 1311, 1338, 1365, 1392, 1419, 1446, 1458, 1485, 1512}
)

// mobDPS and mobArmor are a normal creature's auto-attack DPS and armor by level (index = level), from
// the client's ExpectedStat (wowsims base_stats_auto_gen.go).
var (
	mobDPS = [64]float64{0,
		0.92, 1.39, 1.95, 2.70, 3.61, 4.80, 6.22, 7.23, 8.29, 9.14, 10.32, 11.80, 12.86, 14.17, 15.43, 16.30, 17.48, 18.30, 19.42, 20.52,
		21.29, 22.32, 23.07, 24.06, 24.99, 25.78, 26.82, 27.60, 28.59, 29.63, 30.38, 31.30, 32.09, 33.01, 33.91, 34.73, 35.82, 36.75, 37.91, 39.10,
		40.97, 43.54, 46.45, 50.30, 52.79, 53.87, 55.23, 56.32, 57.64, 59.04, 60.19, 61.66, 62.84, 64.28, 65.62, 66.92, 68.33, 69.64, 71.06, 72.54,
		73.84, 75.30, 76.63}
	mobArmor = [64]float64{0,
		20, 21, 46, 82, 126, 180, 245, 322, 412, 518, 545, 580, 615, 650, 685, 721, 756, 791, 826, 861,
		897, 932, 967, 1002, 1037, 1072, 1108, 1142, 1177, 1212, 1247, 1283, 1317, 1353, 1387, 1494, 1607, 1724, 1849, 1980,
		2117, 2262, 2414, 2574, 2742, 2798, 2853, 2907, 2963, 3018, 3072, 3128, 3183, 3237, 3292, 3348, 3402, 3457, 3512, 3566,
		3622, 3677, 3731}
)

// protRank is one ability rank. dmg grows by perLevel for each level past learn, up to growth levels.
type protRank struct {
	learn         int
	dmg, perLevel float64
	growth        int
	cost          float64 // mana
	pct           float64 // Holy Strike: share of (weapon damage + flat + spell power) dealt
}

const (
	sealCoef, judgeCoef, consCoef, strikeCoef, holyShieldCoef = 0.082, 0.352, 0.042, 0.429, 0.065

	judgeManaPct = 0.06 // of base mana
	consSecs     = 8.0  // cooldown, duration and ticks
	consTargets  = 4    // only the first 4 enemies take the part spell power adds to
	mobSwing     = 2.0  // seconds; our assumption
	shieldMana   = 0.04 // Shield Specialization: share of max mana per block, once per 3 s
)

var (
	sealRanks = []protRank{{learn: 10, dmg: 5, cost: 40}, {learn: 18, dmg: 7, cost: 60}, {learn: 26, dmg: 11, cost: 90},
		{learn: 34, dmg: 16, cost: 120}, {learn: 42, dmg: 21, cost: 140}, {learn: 50, dmg: 26, cost: 170}, {learn: 58, dmg: 29, cost: 200}}
	judgeRanks = []protRank{{learn: 10, dmg: 19, perLevel: 1.4, growth: 6}, {learn: 18, dmg: 30, perLevel: 1.77, growth: 6},
		{learn: 26, dmg: 46.07, perLevel: 2.07, growth: 5}, {learn: 34, dmg: 61, perLevel: 2.29, growth: 6},
		{learn: 42, dmg: 79, perLevel: 2.8, growth: 6}, {learn: 50, dmg: 101, perLevel: 3.03, growth: 6},
		{learn: 58, dmg: 125, perLevel: 3.03, growth: 6}}
	// Consecration: dmg is a tick on each of the first 4 enemies, both parts added.
	consRanks = []protRank{{learn: 20, dmg: 6, cost: 135}, {learn: 30, dmg: 10, cost: 235}, {learn: 40, dmg: 17, cost: 320},
		{learn: 50, dmg: 28, cost: 435}, {learn: 60, dmg: 39, cost: 565}}
	strikeRanks = []protRank{{6, 12, 0.1, 5, 5, 0.25}, {12, 17, 0.1, 5, 9, 0.29}, {20, 19, 0.2, 5, 12, 0.32}, {28, 24, 0.3, 5, 14, 0.36},
		{36, 31, 1, 5, 16, 0.39}, {44, 53, 1.5, 5, 17, 0.43}, {52, 68, 2.8, 5, 19, 0.46}, {60, 93, 3.2, 5, 20, 0.50}}
	holyShieldRanks = []protRank{{learn: 30, dmg: 62, cost: 100}, {learn: 40, dmg: 90, cost: 150}, {learn: 50, dmg: 125, cost: 195}, {learn: 60, dmg: 181, cost: 240}}
	// Blessing of Wisdom: dmg is mana per 5 s.
	wisdomRanks  = []protRank{{learn: 14, dmg: 12}, {learn: 24, dmg: 18}, {learn: 34, dmg: 24}, {learn: 44, dmg: 30}, {learn: 54, dmg: 36}, {learn: 60, dmg: 40}}
	retAuraRanks = []protRank{{learn: 16, dmg: 5}, {learn: 26, dmg: 8}, {learn: 36, dmg: 12}, {learn: 46, dmg: 16}, {learn: 56, dmg: 20}}
)

// Paladin talents the model uses.
const (
	Redoubt              Talent = "redoubt"
	Precision            Talent = "precision"
	ShieldSpecialization Talent = "shieldspecialization"
	Toughness            Talent = "toughness"
	ImpRighteousFury     Talent = "improvedrighteousfury"
	HolyShieldTalent     Talent = "holyshield"
	Reckoning            Talent = "reckoning"
	IronCreed            Talent = "ironcreed"
	Shieldsworn          Talent = "shieldsworn"
	Benediction          Talent = "benediction"
	ImpJudgement         Talent = "improvedjudgement"
	SanctifiedJudgement  Talent = "sanctifiedjudgement"
	Conviction           Talent = "conviction"
	SacredArbiter        Talent = "sacredarbiter"
	DivineIntellect      Talent = "divineintellect"
	TwoHandSpec          Talent = "twohandedweaponspecialization"
	Deflection           Talent = "deflection"
	Anticipation         Talent = "anticipation"
	DivineStrength       Talent = "divinestrength"     // +2% Strength a rank
	ChampionOfTheLight   Talent = "championofthelight" // 12% of Intellect as spell damage a rank (EV-0266)
)

// protTalentOrder: the level each point lands at (Wowhead's 0/32/19 levelling build, 2026-11-06).
var protTalentOrder = map[Talent][]int{
	Benediction: {10, 11, 12, 13, 14}, SanctifiedJudgement: {15, 16, 17}, Conviction: {18, 19, 59},
	Redoubt: {22, 23, 24, 25, 26}, Precision: {27, 28, 29}, ShieldSpecialization: {33, 34}, Toughness: {35, 36, 41},
	ImpRighteousFury: {38, 39, 40}, HolyShieldTalent: {42}, Reckoning: {43, 44, 45, 46, 47}, IronCreed: {48, 49, 50},
	Shieldsworn: {52}, ImpJudgement: {53, 54}, SacredArbiter: {56}}

// shieldBlock is a shield's block value by item level: Classic's ShieldBlockRegular, columns common,
// uncommon, rare, epic (TBC's epic column is higher and wrong here). Combat logs confirm it in Forever (wowsims EV-0045, EV-0227); the API's
// shield_block is retail's formula (2.5 x armor) and is wrong here. Item levels 1-100.
var shieldBlock = [4]string{
	"1 1 1 1 1 2 2 2 3 3 3 4 4 4 5 5 5 6 6 6 7 7 7 8 8 9 9 9 10 10 11 11 12 12 13 13 14 14 15 15 16 17 17 18 19 20 20 21 22 23 23 24 25 26 27 28 29 30 31 32 33 34 35 36 36 37 38 38 39 40 40 41 42 42 43 44 44 45 46 47 47 48 49 50 51 51 52 53 54 55 55 56 57 58 59 60 61 62 63 64",
	"1 1 1 2 2 2 3 3 3 4 4 4 5 5 5 6 6 6 7 7 7 8 8 9 9 9 10 10 11 11 12 12 13 13 14 14 15 15 16 17 17 18 19 20 20 21 22 23 23 24 25 26 27 28 29 30 31 32 33 34 35 36 36 37 38 38 39 40 40 41 42 42 43 44 44 45 46 47 47 48 49 50 51 51 52 53 54 55 55 56 57 58 59 60 61 62 63 64 65 66",
	"2 3 3 3 4 4 4 5 5 5 6 6 6 7 7 7 8 8 9 9 9 10 10 11 11 12 12 13 13 14 14 15 15 16 17 17 18 19 20 20 21 22 23 23 24 25 26 27 28 29 30 31 32 33 34 35 36 36 37 38 38 39 40 40 41 42 42 43 44 44 45 46 47 47 48 49 50 51 51 52 53 54 55 55 56 57 58 59 60 61 62 63 64 65 66 67 68 69 70 71",
	"4 4 5 5 5 6 6 6 7 7 7 8 8 9 9 9 10 10 11 11 12 12 13 13 14 14 15 15 16 17 17 18 19 20 20 21 22 23 23 24 25 26 27 28 29 30 31 32 33 34 35 36 36 37 38 38 39 40 40 41 42 42 43 44 44 45 46 47 47 48 49 50 51 51 52 53 54 55 55 56 57 58 59 60 61 62 63 64 65 66 67 68 69 70 71 72 73 74 75 76",
}
