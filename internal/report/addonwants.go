package report

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
)

// AddonWant is an item the player still needs for the Tracker page's lists.
type AddonWant struct {
	Name   string
	For    string // the lists it's for
	Need   int64  // units the lists ask for in all
	Left   int64  // units not ticked off yet
	MaxBuy int64  // buy at or under it: the usual price, 0 = not known
}

// AppendWants adds the wants to a finished addon file (AddonData.Lua). The file is built after each
// scan, but a list changes whenever something is ticked, so the web server adds them as it serves it.
func AppendWants(lua []byte, wants map[int64]AddonWant) []byte {
	body, ok := bytes.CutSuffix(lua, []byte("}\n"))
	if !ok || len(wants) == 0 {
		return lua
	}
	var b bytes.Buffer
	b.Write(body)
	b.WriteString("wants={\n")
	for _, id := range slices.Sorted(maps.Keys(wants)) {
		w := wants[id]
		fmt.Fprintf(&b, "[%d]={nm=%s,f=%s,n=%d,l=%d,u=%d},\n", id, luaQuote(w.Name), luaQuote(w.For), w.Need, w.Left, w.MaxBuy)
	}
	b.WriteString("},\n}\n")
	return b.Bytes()
}
