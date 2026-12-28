-- Want.lua: lua addon/AHC/test/want_test.lua (from the repo root).
local dir = arg[0]:match("^(.*)/test/[^/]+$") or "addon/AHC"
local failures = 0
local function eq(name, got, want)
  if got ~= want then
    failures = failures + 1
    print(("FAIL %s: got %s, want %s"):format(name, tostring(got), tostring(want)))
  end
end
dofile(dir .. "/Deals.lua")
dofile(dir .. "/Ledges.lua")
dofile(dir .. "/Want.lua")

local now = 1000000
local data = {generated = now, deals = {}, wants = {
  [1] = {nm = "Ace", f = "Beasts Deck", n = 1, l = 1, u = 1000},
  [2] = {nm = "Two", f = "Beasts Deck", n = 1, l = 1, u = 1000},
  [3] = {nm = "Leather", f = "Living Crown", n = 20, l = 15, u = 100},
  [4] = {nm = "Odd", f = "Thing", n = 1, l = 1, u = 0},
}}
local function find(visit, held)
  local by = {}
  local rows = AHC.FindWants(data, visit, now, held)
  for _, r in ipairs(rows) do by[r.id] = r end
  return by, rows
end

local by, rows = find({browse = {[1] = {min = 1000, qty = 1}, [2] = {min = 1001, qty = 3}, [3] = {min = 90, qty = 500}, [4] = {min = 5, qty = 1}}})
eq("at the limit: buy", by[1].state, "buy")
eq("a single needs no opening", by[1].lead, nil)
eq("over it: wait", by[2].state, "wait")
eq("several: open to see how many", by[3].lead, true)
eq("no usual price", by[4].state, "unknown")
eq("what to buy first", rows[1].state == "buy" and rows[2].state == "buy" and rows[3].id, 2)
eq("buyable", AHC.Buyable(rows), 2)

by = find({browse = {}, exact = {[3] = {{unit = 101, count = 50}, {unit = 80, count = 4}, {unit = 100, count = 6}, {unit = 10, count = 99, own = true}}}})
eq("units under the limit, not your own", by[3].units, 10)
eq("the dearest of them", by[3].price, 100)
eq("not read", by[1].state, "unseen")
by = find({exact = {[3] = {{unit = 60, count = 200}}}})
eq("no more than needed", by[3].units, 15)
by = find({exact = {[1] = {}}, browse = {}})
eq("bought out", by[1].state, "unseen")

-- Bags count before you tick: 20 needed, 5 ticked, 12 carried leaves 8; carried ones aren't
-- subtracted twice (5 carried are the 5 ticked).
local function carry(n) return function(id) return id == 3 and n or id == 1 and 1 or 0 end end
by = find({}, carry(12))
eq("carried", by[3].left, 8)
eq("ticked ones carried", find({}, carry(5))[3].left, 15)
eq("have it", by[1], nil)
eq("names", table.concat(AHC.WantNames(data, carry(20)), ","), "Odd,Two")

eq("tooltip", AHC.WantLine(data, 1, now), "AHC: Need 1 for Beasts Deck, buy up to 10s")
eq("tooltip, no price", AHC.WantLine(data, 4, now), "AHC: Need 1 for Thing")
eq("tooltip, not needed", AHC.WantLine(data, 99, now), nil)
eq("old data judges nothing", #AHC.FindWants(data, {}, now + 7 * 3600), 0)
eq("old data, no tooltip", AHC.WantLine(data, 1, now + 7 * 3600), nil)
eq("no lists", #AHC.FindWants({generated = now}, {}, now), 0)
eq("no data", #AHC.FindWants(nil, {}, now), 0)

-- After a full scan the ones needed in number are opened first; singles needn't be.
local ids = AHC.ToOpen(data, 113, {browse = {[1] = {min = 1, qty = 1}, [3] = {min = 90, qty = 500}}, exact = {}}, now, 60)
eq("opened", table.concat(ids, ","), "3")

if failures > 0 then
  print(failures .. " failed"); os.exit(1)
end
print("ok")
