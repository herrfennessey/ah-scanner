package web

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/herrfennessey/ah-scanner/internal/listing"
	"github.com/herrfennessey/ah-scanner/internal/store"
	"github.com/herrfennessey/ah-scanner/internal/upgrade"
)

// gearItem is an item as the API's preview_item gives it.
func gearItem(id int64, name, inv string, class, sub, ilvl, req int, extra string) store.Item {
	cls := map[int]string{2: "Weapon", 4: "Armor"}[class]
	return store.Item{ID: id, Name: name, Quality: 2, Class: cls, ItemLevel: ilvl, ReqLevel: req, Tooltip: json.RawMessage(fmt.Sprintf(
		`{"inventory_type":{"type":%q},"item_class":{"id":%d},"item_subclass":{"id":%d}%s}`, inv, class, sub, extra))}
}

// protServer lists a few pieces of gear and has a paladin and a druid loaded from the armory.
func protServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv, st := fixture(t, "")
	ctx := context.Background()
	stats := func(s string) string { return `,"stats":[` + s + `]` }
	items := []store.Item{
		gearItem(4820, "Guardian Buckler", "SHIELD", 4, 6, 25, 20, `,"armor":{"value":495},"shield_block":{"value":1237}`+
			stats(`{"type":{"type":"STAMINA"},"value":3}`)),
		gearItem(900001, "Test Scepter", "WEAPONMAINHAND", 2, 4, 26, 21, `,"weapon":{"dps":{"value":14}}`+
			stats(`{"type":{"type":"SPELL_POWER"},"value":12}`)),
		gearItem(900002, "Test Staff", "TWOHWEAPON", 2, 10, 26, 21, `,"weapon":{"dps":{"value":90}}`),
		gearItem(900003, "Test Plate", "CHEST", 4, 4, 26, 21, `,"armor":{"value":900}`),
		gearItem(900004, "Test Mail", "CHEST", 4, 3, 26, 21, `,"armor":{"value":190}`+stats(`{"type":{"type":"EXTRA_ARMOR"},"value":30}`)),
	}
	items = append(items, gearItem(4122, "Bookmaker's Scepter", "WEAPONMAINHAND", 2, 4, 37, 24, `,"weapon":{"dps":{"value":13}}`+
		stats(`{"type":{"type":"INTELLECT"},"value":6}`)))
	items = append(items, gearItem(3210, "Brutal War Axe", "TWOHWEAPON", 2, 1, 28, 23, `,"weapon":{"dps":{"value":30}}`))
	sta := stats(`{"type":{"type":"STAMINA"},"value":9}`)
	items = append(items, gearItem(900005, "Test Robe", "ROBE", 4, 1, 26, 21, sta), gearItem(900006, "Test Leather", "LEGS", 4, 2, 26, 21, sta),
		gearItem(900007, "Test Cloak", "CLOAK", 4, 1, 26, 21, sta))
	var ls []listing.Listing
	for i, it := range items {
		if err := st.SetItem(ctx, it); err != nil {
			t.Fatal(err)
		}
		ls = append(ls, listing.Listing{AuctionID: int64(100 + i), ItemID: it.ID, Quantity: 1, UnitPrice: 10000, Buyout: 10000, TimeLeft: listing.Long})
	}
	// The same axe plain and "of the Physician", which lowers its damage.
	for i, v := range []string{"", "b12911"} {
		ls = append(ls, listing.Listing{AuctionID: int64(200 + i), ItemID: 3210, Variant: v, Quantity: 1, UnitPrice: 10000, Buyout: 10000, TimeLeft: listing.Long})
	}
	if _, err := st.ApplySnapshot(ctx, store.Snapshot{HouseID: 113, Kind: listing.Gear, FetchedAt: time.Now().Unix() - 60, SHA256: "g"}, ls); err != nil {
		t.Fatal(err)
	}
	pally := &character{Name: "Test", Surname: "Pally", Level: 24, Class: "Paladin", Race: "Undead", Faction: "horde", Loaded: time.Now().Unix(),
		Stats: map[string]float64{"strength": 60, "agility": 35, "stamina": 55, "intellect": 40, "spirit": 45, "health": 900, "power": 1000,
			"attack_power": 148, "spell_power": 10, "melee_crit": 5, "spell_crit": 5, "armor": 800, "dodge": 5, "parry": 5, "block": 0, "main_hand_speed": 3.4},
		Equipped: map[string][]upgrade.Item{"MAIN_HAND": {{ID: 1, Name: "Old Maul", InvType: "TWOHWEAPON", DPS: 15, Quality: 2}}},
		Doll:     map[string]*dollItem{"MAIN_HAND": {Item: upgrade.Item{ID: 1, Name: "Old Maul", InvType: "TWOHWEAPON", DPS: 15, Quality: 2}}}}
	charCache.Store("test-pally", pally)
	charCache.Store("test-druid", &character{Name: "Test", Class: "Druid", Level: 24, Loaded: time.Now().Unix()})
	t.Cleanup(func() { charCache.Delete("test-pally"); charCache.Delete("test-druid") })
	return srv
}

type upgradesOut struct {
	Error   string             `json:"error"`
	Rows    []upgrade.Row      `json:"rows"`
	Weights map[string]float64 `json:"weights"`
	Model   protModelOut       `json:"model"`
}

func getUpgrades(t *testing.T, srv *httptest.Server, query string) (int, upgradesOut) {
	t.Helper()
	resp, err := http.Get(srv.URL + "/api/upgrades?" + query)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out upgradesOut
	json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestProtUpgrades(t *testing.T) {
	srv := protServer(t)
	code, out := getUpgrades(t, srv, "character=test-pally&preset=prot&content=dungeon&weapon=shield&min_gain=0")
	if code != 200 {
		t.Fatalf("HTTP %d: %+v", code, out)
	}
	rows, axes := map[int64]upgrade.Row{}, map[string]float64{}
	for _, r := range out.Rows {
		rows[r.Item.ID] = r
		if r.Item.ID == 3210 {
			axes[r.Item.Variant] = r.Item.DPS
		}
	}
	// Block value by item level (9 at 25), not the API's 1237.
	if r := rows[4820]; r.With == nil || r.With.ID != 4122 || r.Item.Block != 9 || r.Item.Armor != 495 {
		t.Errorf("shield should come with the one-hander: %+v", r)
	}
	if r := rows[4820]; r.Health != 45 { // +3 Stamina at 15 health each
		t.Errorf("health %v, want 45", r.Health)
	}
	if r := rows[900001]; r.With == nil || r.With.ID != 4820 {
		t.Errorf("one-hander should come with the shield: %+v", r)
	}
	if len(axes) != 0 {
		t.Errorf("two-handers listed with a shield: %v", axes)
	}
	if r := rows[4122]; r.Item.Stats["SPELL_POWER"] != 30 || r.Item.DPS != 13 {
		t.Errorf("hidden spell power: %+v", r.Item)
	}
	if _, ok := rows[900002]; ok {
		t.Error("a paladin can't use a staff")
	}
	if _, ok := rows[900003]; ok {
		t.Error("plate is learned at 40")
	}
	if r, want := rows[900004], 220*out.Weights["ARMOR"]; r.Gain < want-0.06 || r.Gain > want+0.06 {
		t.Errorf("mail gain %v, want %v (base and bonus armor)", r.Gain, want)
	}
	if out.Model.Kind != "prot" || out.Model.Shield || out.Model.Result.ShieldBonus <= 0 {
		t.Errorf("model: %+v", out.Model)
	}
}

// The weapon option: two-handers alone or one-handers and shields; as worn (a two-hander) by default.
func TestProtWeaponParameter(t *testing.T) {
	srv := protServer(t)
	for query, want := range map[string]string{"": "twohand", "&weapon=twohand": "twohand", "&weapon=shield": "shield", "&weapon=x": "twohand"} {
		code, out := getUpgrades(t, srv, "character=test-pally&preset=prot&content=questing&min_gain=-1000"+query)
		if code != 200 || out.Model.Weapon != want {
			t.Fatalf("%q: HTTP %d, weapon %q, want %q", query, code, out.Model.Weapon, want)
		}
		axes := map[string]float64{}
		for _, r := range out.Rows {
			if two := r.Item.InvType == "TWOHWEAPON"; (r.Slot == "MAIN_HAND" || r.Slot == "OFF_HAND") && two != (want == "twohand") {
				t.Errorf("%q lists %s", query, r.Item.Name)
			}
			if r.Item.ID == 3210 {
				axes[r.Item.Variant] = r.Item.DPS
			}
		}
		if want == "twohand" && (axes[""] != 30 || axes["b12911"] < 22.3 || axes["b12911"] > 22.31) {
			t.Errorf("axe DPS by suffix: %v", axes)
		}
	}
}

// Cloth and leather are hidden for a tank unless asked for; cloaks, always cloth, stay.
func TestProtHidesLightArmor(t *testing.T) {
	srv := protServer(t)
	for query, light := range map[string]bool{"": false, "&light=0": false, "&light=1": true} {
		_, out := getUpgrades(t, srv, "character=test-pally&preset=prot&content=dungeon&min_gain=0"+query)
		got := map[int64]bool{}
		for _, r := range out.Rows {
			got[r.Item.ID] = true
		}
		if got[900005] != light || got[900006] != light || !got[900007] || !got[900004] {
			t.Errorf("%q: robe %v, leather %v, cloak %v, mail %v", query, got[900005], got[900006], got[900007], got[900004])
		}
	}
}

func TestProtSurvivalParameter(t *testing.T) {
	srv := protServer(t)
	for query, want := range map[string]float64{"content=dungeon": 1, "content=questing": 0.5, "content=dungeon&survival=0": 0,
		"content=dungeon&survival=": 1, "content=dungeon&survival=-1": 1, "content=dungeon&survival=NaN": 1, "content=boss&survival=2": 2} {
		code, out := getUpgrades(t, srv, "character=test-pally&preset=prot&"+query)
		if code != 200 || out.Model.Profile.Survival != want {
			t.Errorf("%s: HTTP %d, survival %v, want %v", query, code, out.Model.Profile.Survival, want)
		}
	}
}

func TestUpgradesRefuseAnotherClassesSpec(t *testing.T) {
	srv := protServer(t)
	for _, q := range []string{"character=test-pally&preset=feral", "character=test-pally&preset=resto", "character=test-druid&preset=prot"} {
		if code, _ := getUpgrades(t, srv, q); code != 422 {
			t.Errorf("%s: HTTP %d, want 422", q, code)
		}
	}
}

// Every talent the Protection model reads has to be read from the armory.
func TestPaladinTalentsAreMapped(t *testing.T) {
	mapped := map[upgrade.Talent]bool{}
	for _, k := range talentByName {
		mapped[k] = true
	}
	for _, k := range []upgrade.Talent{upgrade.TwoHandSpec, upgrade.DivineStrength, upgrade.ChampionOfTheLight, upgrade.Conviction, upgrade.Precision} {
		if !mapped[k] {
			t.Errorf("%s isn't in talentByName", k)
		}
	}
}

// The model reads the Protection group on a sheet taken in it; without one, whichever group is left.
func TestProtModelTalentGroup(t *testing.T) {
	protServer(t)
	v, _ := charCache.Load("test-pally")
	c := *v.(*character)
	ret := map[upgrade.Talent]int{upgrade.DivineStrength: 5, upgrade.Conviction: 3}
	c.Specs = map[string]specGroup{"Retribution": {Talents: ret}} // the active Retribution group had fewer points
	if m, err := protModel(&c, "questing", "", ""); err != nil || m.Talents != "Retribution talents from the armory" {
		t.Errorf("%v %+v", err, m.Talents)
	}
	c.Specs = map[string]specGroup{"Retribution": {Active: true, Talents: ret}, "Protection": {Talents: map[upgrade.Talent]int{upgrade.Redoubt: 5}}}
	m, err := protModel(&c, "questing", "", "")
	if want := 148 - 2*(60-60/1.1); err != nil || m.Sheet["ap"] < want-0.01 || m.Sheet["ap"] > want+0.01 {
		t.Errorf("%v: AP %v, want %v without Divine Strength", err, m.Sheet["ap"], want)
	}
}
