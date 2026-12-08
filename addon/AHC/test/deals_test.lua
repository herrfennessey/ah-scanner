-- Plain Lua tests for finding deals: lua addon/AHC/test/deals_test.lua (from the repo root).
local dir = arg[0]:match("^(.*)/test/[^/]+$") or "addon/AHC"
dofile(dir .. "/Deals.lua")

local failures = 0
local function eq(name, got, want)
  if got ~= want then
    failures = failures + 1
    print(("FAIL %s: got %s, want %s"):format(name, tostring(got), tostring(want)))
  end
end

local now = 1000 * 3600
local function data()
  return {
    v = 2, generated = now, start = now, cut = {[113] = 0.05}, items = {}, minprofit = 10000,
    deals = {
      [1] = {nm = "Widget", b = {[113] = {u = 1000, n = 30, s = 1500, h = 116, e = 1400, p = "hold"}}}, -- resold on Blackwater
      [2] = {nm = "Gadget", b = {[113] = {u = 5000, n = 10, s = 9000, h = 116, e = 7500, p = "check_in"}}},
    },
  }
end

-- Cheapest first up to the cap; listings over the limit are left.
local rows = AHC.FindDeals(data(), 113, {[1] = {{unit = 900, count = 20}, {unit = 800, count = 20}, {unit = 1100, count = 50}}}, now)
eq("one row", #rows, 1)
local r = rows[1] or {}
eq("id", r.id, 1)
eq("name", r.name, "Widget")
eq("capped units", r.units, 30)
eq("highest price taken", r.price, 900)
eq("profit", r.profit, 20 * (1400 - 800) + 10 * (1400 - 900))
eq("limit", r.limit, 1000)
eq("sell", r.sell, 1500)
eq("sell house", r.sellHouse, 116)
eq("play", r.play, "hold")

-- Under the minimum profit: nothing.
eq("under 1g", #AHC.FindDeals(data(), 113, {[1] = {{unit = 1000, count = 20}}}, now), 0) -- 20 × 4s = 8000

-- Bid-only rows, empty rows, items and houses without limits are ignored.
eq("bid only", #AHC.FindDeals(data(), 113, {[1] = {{unit = 0, count = 30}}}, now), 0)
eq("empty", #AHC.FindDeals(data(), 113, {[1] = {{unit = 500, count = 0}}}, now), 0)
eq("no limit for the item", #AHC.FindDeals(data(), 113, {[99] = {{unit = 1, count = 100}}}, now), 0)
eq("no limit on that house", #AHC.FindDeals(data(), 116, {[1] = {{unit = 500, count = 30}}}, now), 0)
eq("unknown house", #AHC.FindDeals(data(), nil, {[1] = {{unit = 500, count = 30}}}, now), 0)

-- Stale, old-format or missing data: nothing, and no error.
eq("stale", #AHC.FindDeals(data(), 113, {[1] = {{unit = 500, count = 30}}}, now + 7 * 3600), 0)
local v1 = data(); v1.deals = nil; v1.minprofit = nil
eq("v1 data", #AHC.FindDeals(v1, 113, {[1] = {{unit = 500, count = 30}}}, now), 0)
eq("no data", #AHC.FindDeals(nil, 113, {[1] = {{unit = 500, count = 30}}}, now), 0)

-- Sorted by profit, most first.
rows = AHC.FindDeals(data(), 113, {[1] = {{unit = 500, count = 30}}, [2] = {{unit = 1000, count = 10}}}, now)
eq("two rows", #rows, 2)
eq("most profit first", rows[1] and rows[1].id, 2)

-- Final review: a relist competes with live listings the hourly book didn't have. More live units
-- near the resale than the NUC allowed for (c) shrink the cap; a cheaper live listing lowers the
-- resale (net drops by the difference after the cut).
local rl = data()
rl.cut = {[113] = 0.05}
rl.deals[3] = {nm = "Relist", b = {[113] = {u = 1000, n = 100, s = 1500, h = 113, e = 1400, c = 0, p = "hold"}}}
eq("wall of new competition drops it",
  #AHC.FindDeals(rl, 113, {[3] = {{unit = 800, count = 20}, {unit = 1100, count = 300}}}, now), 0)
rows = AHC.FindDeals(rl, 113, {[3] = {{unit = 500, count = 50}, {unit = 1300, count = 5}}}, now)
eq("small competition keeps it", #rows, 1)
eq("resale under the cheaper live listing", rows[1] and rows[1].sell, 1299)
eq("profit at the lower resale", rows[1] and rows[1].profit, 50 * (1400 - math.floor(201 * 0.95 + 0.5) - 500))
eq("allowed-for competition doesn't shrink it", #AHC.FindDeals(rl, 113, {[3] = {{unit = 500, count = 50}}}, now), 1)
-- A much lower resale lowers the limit in proportion: 1001 -> resale 1000 nets 925, so the most
-- to pay is 1000 * 925 / 1400 = 660, not 924. 99 at 800 would clear the 1g floor (+1g24s) at a
-- 15.6% return, under the 20% the limit stands for.
eq("lower resale keeps the return", #AHC.FindDeals(rl, 113, {[3] = {{unit = 800, count = 99}, {unit = 1001, count = 1}}}, now), 0)
-- Taking less leaves cheap units behind, and they compete with the resale too: 100 at 500 and 30
-- at 1400 shrink the cap to 70, so 30 at 500 stay listed: the resale goes to 499, under the limit.
eq("left-behind units compete", #AHC.FindDeals(rl, 113, {[3] = {{unit = 500, count = 100}, {unit = 1400, count = 30}}}, now), 0)
rl.deals[3].b[113].c = 400
eq("competition the NUC allowed for", #AHC.FindDeals(rl, 113, {[3] = {{unit = 800, count = 20}, {unit = 1600, count = 300}}}, now), 1)

-- Modern AH: a browse (Auctionator's full scan) gives each item's cheapest price and total units
-- only. An item whose cheapest is under its limit is a lead; its profit is an upper bound (as if
-- every unit, up to the cap, were that cheap). Exact listings, once searched, win over the browse.
local ld = data()
local leads = AHC.Judge(ld, 113, {browse = {[1] = {min = 800, qty = 500}, [2] = {min = 6000, qty = 3}}, exact = {}}, now)
eq("lead found", #leads, 1)
eq("lead flagged", leads[1] and leads[1].lead, true)
eq("lead price", leads[1] and leads[1].price, 800)
eq("lead upper bound", leads[1] and leads[1].profit, 30 * (1400 - 800))
eq("lead under 1g dropped", #AHC.Judge(ld, 113, {browse = {[1] = {min = 1000, qty = 20}}, exact = {}}, now), 0)
eq("lead with few units", AHC.Judge(ld, 113, {browse = {[1] = {min = 500, qty = 20}}, exact = {}}, now)[1].profit, 20 * 900)
local mixed = AHC.Judge(ld, 113, {browse = {[1] = {min = 800, qty = 500}}, exact = {[1] = {{unit = 900, count = 20}}}}, now)
eq("exact wins", mixed[1] and mixed[1].lead, nil)
eq("exact units", mixed[1] and mixed[1].units, 20)
eq("exact gone wins", #AHC.Judge(ld, 113, {browse = {[1] = {min = 800, qty = 500}}, exact = {[1] = {}}}, now), 0)
eq("stale judge", #AHC.Judge(ld, 113, {browse = {[1] = {min = 800, qty = 500}}, exact = {}}, now + 7 * 3600), 0)
eq("lead line", AHC.DealLine({name = "Thunderwood", lead = true, price = 12000, limit = 14500, sell = 18000, sellHouse = 113,
  play = "hold", profit = 380000}), "Thunderwood from 1g20s (limit 1g45s), resell ~1g80s on Horde, hold  up to +38g")

-- A lead resold on the house it's bought on keeps the NUC's resale (at most the cheapest of the
-- last hourly scan): after a scan the cheapest live listing is usually the bargain itself, so it
-- can't cap the resale. Thunderwood dumped at 1g20s, limit 1g45s, resale 1g80s.
local here = data()
here.deals[5] = {nm = "Thunderwood", b = {[113] = {u = 14500, n = 40, s = 18000, h = 113, e = 17000, c = 0, p = "hold"}}}
local lr = AHC.Judge(here, 113, {browse = {[5] = {min = 12000, qty = 30}}, exact = {}}, now)
eq("relist lead kept", #lr, 1)
eq("relist lead resale", lr[1] and lr[1].sell, 18000)
eq("relist lead profit", lr[1] and lr[1].profit, 30 * (17000 - 12000))
-- Fresh limits sit under the market: Arcanite at 36g40s against a 28g57s limit is no lead.
local arc = data()
arc.deals[5] = {nm = "Arcanite Bar", b = {[113] = {u = 285689, n = 105, s = 364029, h = 113, e = 342827, c = 236, p = "hold"}}}
eq("over the limit, no lead", #AHC.Judge(arc, 113, {browse = {[5] = {min = 363997, qty = 406}}, exact = {}}, now), 0)
eq("cross lead kept", #AHC.Judge(arc, 116, {browse = {[1] = {min = 800, qty = 500}}, exact = {}}, now), 0) -- no 116 limit
local cross = data()
cross.deals[1].b[116] = {u = 1000, n = 30, s = 1500, h = 113, e = 1400, c = 0, p = "hold"}
eq("lead sold on the other house kept", #AHC.Judge(cross, 116, {browse = {[1] = {min = 800, qty = 500}}, exact = {}}, now), 1)

-- Money and the line.
eq("money 1g20s", AHC.Money(12050), "1g20s")
eq("money 1g05s", AHC.Money(10500), "1g05s")
eq("money 1g", AHC.Money(10000), "1g")
eq("money 45s", AHC.Money(4500), "45s")
eq("money 45s50c", AHC.Money(4550), "45s50c")
eq("money 12c", AHC.Money(12), "12c")
eq("line", AHC.DealLine({name = "Thunderwood", units = 40, price = 12000, limit = 14500, sell = 18000, sellHouse = 113,
  play = "hold", profit = 380000}), "Thunderwood ×40 at 1g20s (limit 1g45s), resell ~1g80s on Horde, hold  +38g")
eq("line check in", AHC.DealLine({name = "X", units = 1, price = 100, limit = 100, sell = 200, sellHouse = 116,
  play = "check_in", profit = 10000}), "X ×1 at 1s (limit 1s), resell ~2s on Blackwater, check in  +1g")

if failures > 0 then
  print(failures .. " failed"); os.exit(1)
end
print("ok")
