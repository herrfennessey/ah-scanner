//go:build ignore

// gen writes data.go: every recipe of a profession that makes an item, from the WoW Forever client
// tables wago.tools publishes (SkillLineAbility, SpellName, SpellEffect, SpellReagents),
// reconciled against the Blizzard profession API, with the learn skill and source joined in from
// the Warcraft Wiki's Forever pattern list (wiki_<key>.tsv).
//
//	go run gen.go -build 1.60.1.70959 -config ../../deploy/config.yaml
//
// The API needs BLIZZARD_CLIENT_ID / BLIZZARD_CLIENT_SECRET (see .envrc.example).
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"flag"
	"fmt"
	"go/format"
	"io"
	"log"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/herrfennessey/ah-scanner/internal/blizzard"
	"github.com/herrfennessey/ah-scanner/internal/config"
)

type prof struct {
	key, name string
	line      int
}

var profs = []prof{{"leatherworking", "Leatherworking", 165}, {"cooking", "Cooking", 185}}

type reagent struct{ item, qty int64 }

type recipe struct {
	spell, recipe int64
	name          string
	item, per     int64
	reagents      []reagent
	learn         int
	yellow, grey  int
	bop           bool
	source        string
	origin        string
	onList        bool
}

func main() {
	build := flag.String("build", "", "wowf client build, e.g. 1.60.1.70959 (https://wago.tools/api/builds)")
	cfgPath := flag.String("config", "../../deploy/config.yaml", "config for the Blizzard API")
	flag.Parse()
	if *build == "" {
		log.Fatal("-build is required")
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Fatal(err)
	}
	api := blizzard.New(cfg.APIBase, cfg.TokenURL, cfg.ClientID, cfg.ClientSecret, cfg.Locale, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ns := "static-forever-" + cfg.Region

	sla := table(*build, "SkillLineAbility")
	names := map[int64]string{}
	for _, r := range table(*build, "SpellName") {
		names[num(r["ID"])] = r["Name_lang"]
	}
	type made struct{ item, per int64 }
	creates := map[int64]made{}
	for _, r := range table(*build, "SpellEffect") {
		if r["Effect"] != "24" {
			continue
		}
		f, err := strconv.ParseFloat(r["EffectBasePointsF"], 64)
		if err != nil || f < 1 {
			f = 1
		}
		creates[num(r["SpellID"])] = made{num(r["EffectItemType"]), int64(math.Round(f))}
	}
	reagents := map[int64][]reagent{}
	for _, r := range table(*build, "SpellReagents") {
		var rs []reagent
		for i := 0; i < 8; i++ {
			if id, n := num(r[fmt.Sprint("Reagent_", i)]), num(r[fmt.Sprint("ReagentCount_", i)]); id > 0 && n > 0 {
				rs = append(rs, reagent{id, n})
			}
		}
		reagents[num(r["SpellID"])] = rs
	}

	// Binding of every item, from the client's item table: Bonding 1 is "binds when picked up"
	// (2 on equip, 3 on use, 4 quest, 5 account; 2, 3 and 5 match the API's tooltips).
	bonding := map[int64]int64{}
	for _, r := range table(*build, "ItemSparse") {
		bonding[num(r["ID"])] = num(r["Bonding"])
	}

	var out bytes.Buffer
	apiBuild := ""
	for _, p := range profs {
		apiRecipes, b := apiCatalogue(api, ns, p.line)
		apiBuild = b
		var recs []recipe
		seen := map[int64]bool{}
		skipped := 0
		for _, r := range sla {
			if num(r["SkillLine"]) != int64(p.line) {
				continue
			}
			id, spell := num(r["ID"]), num(r["Spell"])
			m, ok := creates[spell]
			if !ok || m.item == 0 {
				skipped++
				continue
			}
			rc := recipe{spell: spell, recipe: id, name: names[spell], item: m.item, per: m.per, reagents: reagents[spell],
				yellow: int(num(r["TrivialSkillLineRankLow"])), grey: int(num(r["TrivialSkillLineRankHigh"])), origin: "client-only"}
			if a, ok := apiRecipes[id]; ok {
				seen[id] = true
				rc.origin = "both"
				if a.item != rc.item || a.per != rc.per || !sameReagents(a.reagents, rc.reagents) {
					fmt.Printf("mismatch %d %s: client item %d×%d %v, api item %d×%d %v\n", id, rc.name, rc.item, rc.per, rc.reagents, a.item, a.per, a.reagents)
				}
			}
			recs = append(recs, rc)
		}
		for id, a := range apiRecipes {
			if !seen[id] {
				a.origin = "api-only"
				recs = append(recs, a)
				fmt.Printf("api-only %d %s (item %d)\n", id, a.name, a.item)
			}
		}
		joinWiki(recs, "wiki_"+p.key+".tsv")
		nb := 0
		for i := range recs {
			if b, ok := bonding[recs[i].item]; ok {
				recs[i].bop = b == 1
			} else {
				nb++
			}
		}
		fmt.Printf("binding unknown for %d products (not in this build's ItemSparse)\n", nb)
		sort.Slice(recs, func(i, j int) bool {
			a, b := recs[i], recs[j]
			ay, by := a.yellow, b.yellow
			if ay == 0 {
				ay = 1 << 20
			}
			if by == 0 {
				by = 1 << 20
			}
			if ay != by {
				return ay < by
			}
			if a.name != b.name {
				return a.name < b.name
			}
			return a.recipe < b.recipe
		})
		fmt.Printf("%s: %d recipes (%d skill-line rows make no item)\n", p.name, len(recs), skipped)
		fmt.Fprintf(&out, "var %s = Profession{Key: %q, Name: %q, SkillLine: %d, Recipes: []Recipe{\n", p.key, p.key, p.name, p.line)
		for _, r := range recs {
			var rs []string
			for _, x := range r.reagents {
				rs = append(rs, fmt.Sprintf("{%d, %d}", x.item, x.qty))
			}
			fmt.Fprintf(&out, "\t{Spell: %d, Recipe: %d, Name: %q, Item: %d, Per: %d, Reagents: []Reagent{%s}, Learn: %d, Yellow: %d, Grey: %d, Source: %q, Origin: %q, OnList: %t, BoP: %t},\n",
				r.spell, r.recipe, r.name, r.item, r.per, strings.Join(rs, ", "), r.learn, r.yellow, r.grey, r.source, r.origin, r.onList, r.bop)
		}
		out.WriteString("}}\n\n")
	}

	var b bytes.Buffer
	fmt.Fprintf(&b, "// Code generated by gen.go from wago.tools WoW Forever build %s, the Blizzard profession API (%s) and the Warcraft Wiki; DO NOT EDIT.\n\n", *build, apiBuild)
	b.WriteString("package profession\n\n")
	fmt.Fprintf(&b, "// ClientBuild is the client build the tables were read from; APIBuild is the API's static namespace.\nconst (\n\tClientBuild = %q\n\tAPIBuild    = %q\n)\n\n", *build, apiBuild)
	b.Write(out.Bytes())
	src, err := format.Source(b.Bytes())
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("data.go", src, 0o644); err != nil {
		log.Fatal(err)
	}
}

// apiCatalogue reads every recipe of a profession from the Blizzard API, keyed by recipe id, and
// the build named in the namespace the API answered from.
func apiCatalogue(api *blizzard.Client, ns string, line int) (map[int64]recipe, string) {
	ctx := context.Background()
	q := url.Values{"namespace": {ns}}
	type ref struct {
		ID int64 `json:"id"`
	}
	var p struct {
		Tiers []ref `json:"skill_tiers"`
	}
	if err := api.GetJSON(ctx, fmt.Sprintf("/data/wow/profession/%d", line), q, &p); err != nil {
		log.Fatal(err)
	}
	ids := map[int64]bool{}
	for _, t := range p.Tiers {
		var tier struct {
			Categories []struct {
				Recipes []ref `json:"recipes"`
			} `json:"categories"`
			Recipes []ref `json:"recipes"`
		}
		if err := api.GetJSON(ctx, fmt.Sprintf("/data/wow/profession/%d/skill-tier/%d", line, t.ID), q, &tier); err != nil {
			log.Fatal(err)
		}
		for _, c := range tier.Categories {
			for _, r := range c.Recipes {
				ids[r.ID] = true
			}
		}
		for _, r := range tier.Recipes {
			ids[r.ID] = true
		}
	}
	out := map[int64]recipe{}
	build := ""
	nsRe := regexp.MustCompile(`namespace=([^&"]+)`)
	for id := range ids {
		var r struct {
			Links struct {
				Self struct {
					Href string `json:"href"`
				} `json:"self"`
			} `json:"_links"`
			Name    string `json:"name"`
			Crafted struct {
				ID int64 `json:"id"`
			} `json:"crafted_item"`
			Qty struct {
				Value float64 `json:"value"`
			} `json:"crafted_quantity"`
			Reagents []struct {
				Reagent ref   `json:"reagent"`
				Qty     int64 `json:"quantity"`
			} `json:"reagents"`
		}
		// A failed fetch is not evidence the recipe is gone: stop rather than write a catalogue
		// without it (the client retries transient errors itself).
		if err := api.GetJSON(ctx, fmt.Sprintf("/data/wow/recipe/%d", id), q, &r); err != nil {
			log.Fatalf("recipe %d: %v", id, err)
		}
		if m := nsRe.FindStringSubmatch(r.Links.Self.Href); m != nil {
			build = m[1]
		}
		if r.Crafted.ID == 0 {
			continue
		}
		per := int64(math.Round(r.Qty.Value))
		if per < 1 {
			per = 1
		}
		rc := recipe{recipe: id, name: r.Name, item: r.Crafted.ID, per: per}
		for _, x := range r.Reagents {
			rc.reagents = append(rc.reagents, reagent{x.Reagent.ID, x.Qty})
		}
		out[id] = rc
	}
	return out, build
}

// joinWiki fills learn skill and source from the wiki list, by name. Where several recipes or
// wiki rows share a name (Turtle Scale Gloves at 180 and 205), the row whose skill is the recipe's
// yellow - 20 is taken, the usual gap on that page; anything else stays unknown.
func joinWiki(recs []recipe, path string) {
	f, err := os.Open(path)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	type row struct {
		skill  int
		source string
	}
	wiki := map[string][]row{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		c := strings.Split(line, "\t")
		if len(c) < 3 {
			log.Fatalf("%s: bad row %q", path, line)
		}
		sk, err := strconv.Atoi(c[1])
		if err != nil {
			log.Fatalf("%s: bad skill in %q", path, line)
		}
		k := strings.ToLower(c[0])
		wiki[k] = append(wiki[k], row{sk, c[2]})
	}
	byName := map[string]int{}
	for _, r := range recs {
		byName[strings.ToLower(r.name)]++
	}
	used := map[string]bool{}
	unmatched := 0
	for i := range recs {
		r := &recs[i]
		k := strings.ToLower(r.name)
		cands := wiki[k]
		if len(cands) == 0 {
			unmatched++
			continue
		}
		pick := func(rs []row) (row, bool) {
			set := map[row]bool{}
			for _, x := range rs {
				set[x] = true
			}
			if len(set) != 1 {
				return row{}, false
			}
			return rs[0], true
		}
		w, ok := row{}, false
		if byName[k] == 1 {
			w, ok = pick(cands)
		}
		if !ok && r.yellow > 0 {
			var near []row
			for _, x := range cands {
				if x.skill == r.yellow-20 {
					near = append(near, x)
				}
			}
			w, ok = pick(near)
		}
		if !ok {
			fmt.Printf("wiki: ambiguous %q (recipe %d, yellow %d): %v\n", r.name, r.recipe, r.yellow, cands)
			unmatched++
			continue
		}
		r.learn, r.source, r.onList = w.skill, w.source, true
		used[k] = true
	}
	unused := 0
	for k := range wiki {
		if !used[k] {
			unused++
			fmt.Printf("wiki: no recipe named %q\n", k)
		}
	}
	fmt.Printf("wiki: %d recipes matched, %d without a row, %d wiki names unused\n", len(recs)-unmatched, unmatched, unused)
}

func sameReagents(a, b []reagent) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[reagent]int{}
	for _, x := range a {
		m[x]++
	}
	for _, x := range b {
		m[x]--
	}
	for _, v := range m {
		if v != 0 {
			return false
		}
	}
	return true
}

func num(s string) int64 {
	if s == "" {
		return 0
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		log.Fatalf("not a number: %q", s)
	}
	return n
}

func table(build, name string) []map[string]string {
	u := "https://wago.tools/db2/" + name + "/csv?build=" + build
	resp, err := http.Get(u)
	if err != nil {
		log.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		log.Fatalf("%s: %s %s", u, resp.Status, body)
	}
	recs, err := csv.NewReader(resp.Body).ReadAll()
	if err != nil || len(recs) == 0 {
		log.Fatalf("%s: %v", u, err)
	}
	var rows []map[string]string
	for _, rec := range recs[1:] {
		m := map[string]string{}
		for i, h := range recs[0] {
			m[h] = rec[i]
		}
		rows = append(rows, m)
	}
	return rows
}
