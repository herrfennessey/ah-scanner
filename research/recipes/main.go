// Command recipes dumps the profession recipe catalogue as JSON for the research harness
// (research/craftbook.py, research/crafttime.py).
//
//	go run ./research/recipes [-out research/cache_craft/recipes.json]
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/herrfennessey/ah-scanner/internal/profession"
)

type reagent struct {
	Item int64 `json:"item"`
	Qty  int64 `json:"qty"`
}

type recipe struct {
	Profession string    `json:"profession"`
	Name       string    `json:"name"`
	Item       int64     `json:"item"`
	Per        int64     `json:"per"`
	BoP        bool      `json:"bop"`
	Reagents   []reagent `json:"reagents"`
}

func main() {
	out := flag.String("out", "research/cache_craft/recipes.json", "output file")
	flag.Parse()
	var rs []recipe
	for _, p := range profession.All() {
		for _, r := range p.Recipes {
			x := recipe{Profession: p.Key, Name: r.Name, Item: r.Item, Per: r.Per, BoP: r.BoP}
			for _, g := range r.Reagents {
				x.Reagents = append(x.Reagents, reagent{g.Item, g.Qty})
			}
			rs = append(rs, x)
		}
	}
	b, err := json.MarshalIndent(rs, "", " ")
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("%d recipes -> %s", len(rs), *out)
}
