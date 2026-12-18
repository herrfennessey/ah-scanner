-- Plain Lua tests for the ledge rule: lua addon/AHC/test/ledges_test.lua (from the repo root).
local dir = arg[0]:match("^(.*)/test/[^/]+$") or "addon/AHC"
dofile(dir .. "/Deals.lua")
dofile(dir .. "/Ledges.lua")

local failures = 0
local function eq(name, got, want)
  if got ~= want then
    failures = failures + 1
    print(("FAIL %s: got %s, want %s"):format(name, tostring(got), tostring(want)))
  end
end

local now = 1000 * 3600
local function data()
  return {generated = now, cut = {[113] = 0.05}, minprofit = 10000, deals = {},
    ledgerule = {house = 113, profit = 30000, cost = 3200000, roi = 0.2, gap = 1.1, band = 1.05, clear = 12},
    ledges = {[7] = {nm = "Widget", t = 3570, n = 1500, d = 30, v = {3570, 1500}}}}
end
-- The same book as plateau() in internal/report/resets_test.go, which must give the same answer.
local function book() return {{unit = 2500, count = 60}, {unit = 9000, count = 5000}, {unit = 3500, count = 600}, {unit = 2500, count = 40}} end
local function find(b, d) return AHC.FindLedge(d or data(), 113, 7, b or book(), now) end

local r = find() or {}
eq("buys all of it", r.units, 100)
eq("up to", r.price, 2500)
eq("cost", r.cost, 250000)
eq("relist at the shelf", r.sell, 3500)
eq("profit", r.profit, 332500 - 250000 - 3000)

local function gone(name, b, d) eq(name, find(b, d), nil) end
local b = book(); b[3].count = 99
gone("a shelf thinner than the dump", b)
b = book(); b[1].unit, b[4].unit = 2800, 2800
gone("under 20% return", b)
b = book(); b[1].count = 1; b[4].count = 29
gone("under 3g", b)
b = book(); b[1].own = true
gone("your own listing in the dump", b)
b = book(); b[3].own = true
eq("your own listing on the shelf", find(b) ~= nil, true)
b = book(); b.at = now - 901
gone("read over 15 minutes ago", b)
gone("nothing listed", {})
gone("no shelf", {{unit = 2500, count = 100}})
local d = data(); d.ledges[7].t = 3499
gone("a shelf over the usual price", nil, d)
d = data(); d.ledges[7].n = 99
gone("more than buyers took at any price", nil, d)
d = data(); d.ledges[7].v = {3570, 99}
gone("won't sell out in 12 hours", nil, d)
d = data(); d.ledges[7].v = {3570, 50, 3000, 5000}
gone("buyers took it cheaper", nil, d)
d = data(); d.ledges[7].v = {3570, 100}
eq("sells out in 12 hours", (find(nil, d) or {}).hours, 12)
eq("hours to sell out", r.hours, 1)
d = data(); d.ledges[7].v = nil
gone("data from before the pace was sent", nil, d)
d = data(); d.ledgerule.cost = 249999
gone("over the most to spend", nil, d)
d = data(); d.ledges = nil
gone("data without ledges", nil, d)
d = data(); d.generated = now - 7 * 3600
gone("stale data", nil, d)
eq("another house", AHC.FindLedge(data(), 116, 7, book(), now), nil)
eq("another item", AHC.FindLedge(data(), 113, 8, book(), now), nil)
eq("several prices in the dump", (find({{unit = 2000, count = 50}, {unit = 2400, count = 50}, {unit = 3500, count = 600}}) or {}).price, 2400)

-- Judge lists it, once per item, the better of a deal and a ledge.
local function judge(d2) return AHC.Judge(d2, 113, {browse = {}, exact = {[7] = book()}}, now) end
local rows = judge(data())
eq("judged", #rows == 1 and rows[1].ledge, true)
eq("line", AHC.DealLine(rows[1]), "Widget: buy all 100 up to 25s (25g), relist at 35s on Horde  +7g95s")
d = data(); d.deals[7] = {nm = "Widget", b = {[113] = {u = 2600, n = 100, s = 9000, h = 116, e = 8000, p = "hold"}}}
rows = judge(d)
eq("one row an item", #rows, 1)
eq("the better one", rows[1].ledge, nil)
d.deals[7].b[113].e = 2700
eq("the ledge when better", judge(d)[1].ledge, true)

-- A browse shows only the cheapest price and the total: could it be a ledge?
eq("bound", AHC.LedgeBound(data(), 113, 7, 2500, 5700, now) >= 79500, true)
eq("at its usual price", AHC.LedgeBound(data(), 113, 7, 3400, 5700, now), nil)
eq("too few units", AHC.LedgeBound(data(), 113, 7, 2500, 30, now), nil)
eq("no limits", AHC.LedgeBound(data(), 113, 8, 1, 5700, now), nil)
eq("bound on the other house", AHC.LedgeBound(data(), 116, 7, 2500, 5700, now), nil)

-- The bound never rules out a ledge the rule finds.
math.randomseed(1)
local found = 0
for i = 1, 20000 do
  local ls, qty, min = {}, 0, math.huge
  for j = 1, math.random(2, 6) do
    local l = {unit = math.random(1500, 3800), count = math.random(1, 900)}
    ls[j], qty, min = l, qty + l.count, math.min(min, l.unit)
  end
  local l = find(ls)
  if l then
    found = found + 1
    if (AHC.LedgeBound(data(), 113, 7, min, qty, now) or 0) < l.profit then eq("bound under a real ledge " .. i, false, true) break end
  end
end
eq("random ledges found", found > 100, true)

-- What to open: possible ledges and deal leads in turn, opened items left out.
d = data()
d.ledges[8] = {nm = "Big", t = 100000, n = 1500, d = 0, v = {100000, 1500}}
d.deals[9] = {nm = "Deal", b = {[113] = {u = 1000, n = 100, s = 1500, h = 116, e = 1400, p = "hold"}}}
local visit = {exact = {[7] = {}}, browse = {[7] = {min = 2500, qty = 5700}, [8] = {min = 50000, qty = 500}, [9] = {min = 500, qty = 100},
  [10] = {min = 1, qty = 9}}}
eq("to open", table.concat(AHC.ToOpen(d, 113, visit, now, 10), ","), "8,9")
visit.exact[7] = nil
eq("in turn", table.concat(AHC.ToOpen(d, 113, visit, now, 10), ","), "8,9,7")
eq("at most", table.concat(AHC.ToOpen(d, 113, visit, now, 2), ","), "8,9")

eq("cut short of the shelf", AHC.LadderCut(data(), 113, 7, {{unit = 2500, count = 1}}, now), true)
eq("read past the shelf", AHC.LadderCut(data(), 113, 7, book(), now), false)

if failures > 0 then
  print(failures .. " failed"); os.exit(1)
end
print("ok")
