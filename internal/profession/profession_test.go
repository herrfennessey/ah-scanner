package profession

import "testing"

func byItem(t *testing.T, p Profession, item int64) Recipe {
	t.Helper()
	for _, r := range p.Recipes {
		if r.Item == item {
			return r
		}
	}
	t.Fatalf("no recipe makes item %d", item)
	return Recipe{}
}

func TestCatalogueInvariants(t *testing.T) {
	p, ok := Find("leatherworking")
	if !ok {
		t.Fatal("leatherworking missing")
	}

	// Binding from the client's ItemSparse, checked against the item API (ON_ACQUIRE / ON_EQUIP).
	if !byItem(t, p, 252424).BoP || byItem(t, p, 8191).BoP {
		t.Error("Black Whelp Slippers (252424) binds on pickup; Turtle Scale Helm (8191) on equip")
	}
	helm := byItem(t, p, 8191) // Turtle Scale Helm
	if helm.Yellow != 225 || helm.Grey != 245 || helm.Green() != 235 || helm.Learn != 205 || helm.Source != "Trainer" {
		t.Errorf("helm %+v", helm)
	}
	want := map[int64]int64{4304: 14, 8167: 24, 8343: 1}
	if len(helm.Reagents) != len(want) {
		t.Errorf("helm reagents %v", helm.Reagents)
	}
	for _, x := range helm.Reagents {
		if want[x.Item] != x.Qty {
			t.Errorf("helm reagent %v, want %v", x, want)
		}
	}

	if hide := byItem(t, p, 15407); hide.Per != 2 || hide.Yellow != 225 || hide.Grey != 235 || hide.Learn != 225 {
		t.Errorf("Cured Rugged Hide %+v", hide)
	}
	// Two Turtle Scale Gloves recipes make different items; each gets its own wiki row.
	if g := byItem(t, p, 8187); g.Learn != 180 || g.Source != "Drop" {
		t.Errorf("gloves 8187 %+v", g)
	}
	if g := byItem(t, p, 217270); g.Learn != 205 {
		t.Errorf("gloves 217270 %+v", g)
	}
	if g := byItem(t, p, 8347); g.Learn != 225 || g.Yellow != 220 {
		t.Errorf("Dragonscale Gauntlets %+v", g)
	}
	if h := byItem(t, p, 274490); h.Origin != "api-only" || h.Yellow != 0 || h.OnList {
		t.Errorf("Centaur Hoofwarmers %+v", h)
	}
	if w := byItem(t, p, 34086); w.Yellow != 0 || w.Green() != 0 {
		t.Errorf("Winter Boots %+v", w)
	}

	checkStructure(t, p)
}

// checkStructure holds for every catalogue: each recipe makes an item from reagents, yellow is
// never above grey, and no client spell appears twice.
func checkStructure(t *testing.T, p Profession) {
	t.Helper()
	spells := map[int64]bool{}
	for _, r := range p.Recipes {
		if r.Item <= 0 || r.Per < 1 || len(r.Reagents) == 0 || r.Learn < 0 {
			t.Errorf("bad recipe %+v", r)
		}
		if r.Yellow > 0 && r.Grey > 0 && r.Yellow > r.Grey {
			t.Errorf("%s: yellow %d above grey %d", r.Name, r.Yellow, r.Grey)
		}
		if r.Spell != 0 {
			if spells[r.Spell] {
				t.Errorf("spell %d twice", r.Spell)
			}
			spells[r.Spell] = true
		}
	}
}

func TestCookingCatalogue(t *testing.T) {
	p, ok := Find("cooking")
	if !ok {
		t.Fatal("cooking missing")
	}
	if p.SkillLine != 185 || len(p.Recipes) < 50 {
		t.Fatalf("cooking skill line %d, %d recipes", p.SkillLine, len(p.Recipes))
	}
	// Yellow and grey from the client's SkillLineAbility, learn and source from the wiki, reagents
	// and yield from the client's SpellEffect / SpellReagents (checked against the API by gen.go).
	cases := []struct {
		item, per    int64
		reagents     map[int64]int64
		learn        int
		yellow, grey int
		source       string
	}{
		{2679, 1, map[int64]int64{2672: 1}, 1, 45, 85, "Automatic"},                              // Charred Wolf Meat
		{21072, 1, map[int64]int64{21071: 1, 2678: 1}, 80, 120, 160, "Vendor"},                   // Smoked Sagefish
		{5480, 2, map[int64]int64{5471: 1, 2678: 4}, 110, 150, 190, "Vendor"},                    // Lean Venison
		{21023, 5, map[int64]int64{2692: 1, 9061: 1, 8150: 1, 21024: 1}, 300, 325, 365, "Quest"}, // Dirge's Kickin' Chimaerok Chops
	}
	for _, c := range cases {
		r := byItem(t, p, c.item)
		if r.Per != c.per || r.Learn != c.learn || r.Yellow != c.yellow || r.Grey != c.grey || r.Source != c.source || !r.OnList {
			t.Errorf("%s: %+v, want %+v", r.Name, r, c)
		}
		if len(r.Reagents) != len(c.reagents) {
			t.Errorf("%s reagents %v, want %v", r.Name, r.Reagents, c.reagents)
		}
		for _, x := range r.Reagents {
			if c.reagents[x.Item] != x.Qty {
				t.Errorf("%s reagent %v, want %v", r.Name, x, c.reagents)
			}
		}
	}
	checkStructure(t, p)
}
