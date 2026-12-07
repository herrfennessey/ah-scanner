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
      [1] = {nm = "Widget", b = {[113] = {u = 1000, n = 30, s = 1500, h = 113, e = 1400, p = "hold"}}},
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
eq("sell house", r.sellHouse, 113)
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
