-- Plain Lua tests for the list price: lua addon/AHC/test/price_test.lua (from the repo root).
local dir = arg[0]:match("^(.*)/test/[^/]+$") or "addon/AHC"
dofile(dir .. "/Deals.lua")
dofile(dir .. "/Decide.lua")

local failures = 0
local function eq(name, got, want)
  if got ~= want then
    failures = failures + 1
    print(("FAIL %s: got %s, want %s"):format(name, tostring(got), tostring(want)))
  end
end
local function fmt() return "15:00" end

eq("none listed", AHC.Line("sell", nil, 113, fmt, {p = 2390000, u = 2390000}), "AHC: Sell, list at 239g (none listed; buyers usually pay this)")
eq("cheapest under usual", AHC.Line("sell", nil, 113, fmt, {p = 2000000, c = 2000000, u = 2390000}), "AHC: Sell, list at 200g (cheapest now; buyers usually pay 239g)")
eq("cheapest near usual", AHC.Line("sell", nil, 113, fmt, {p = 2300000, c = 2300000, u = 2390000}), "AHC: Sell, list at 230g (cheapest now)")
eq("cheapest far over usual", AHC.Line("sell", nil, 113, fmt, {p = 2607000, c = 3900000, u = 2370000}), "AHC: Sell, list at 260g70s (cheapest is 390g, but buyers pay 237g)")
eq("no sales", AHC.Line("sell", nil, 113, fmt, {p = 500, c = 500}), "AHC: Sell, list at 5s (cheapest now; no recent sales)")
eq("blackwater, few sales", AHC.Line("sell", nil, 116, fmt, {p = 500, u = 500, f = 1}), "AHC: Sell on Blackwater, list at 5s (none listed; buyers usually pay this, few sales)")
eq("price only", AHC.Line(nil, nil, 113, fmt, {p = 500, u = 500}), "AHC: List at 5s (none listed; buyers usually pay this)")
eq("price only, blackwater", AHC.Line(nil, nil, 116, fmt, {p = 500, u = 500}), "AHC: List at 5s on Blackwater (none listed; buyers usually pay this)")
eq("hold", AHC.Line("hold", 1, 113, fmt, {p = 49900, c = 49900}), "AHC: Hold until 15:00 (list price now 4g99s)")
local cheap = {p = 5044, c = 5044, u = 5540, v = 25000}
eq("vendor pays more: sell", AHC.Line("sell", nil, 113, fmt, cheap), "AHC: Vendor it for 2g50s (list price only 50s44c)")
eq("vendor pays more: price only", AHC.Line(nil, nil, 113, fmt, cheap), "AHC: Vendor it for 2g50s (list price only 50s44c)")
eq("vendor pays more now, but hold", AHC.Line("hold", 1, 113, fmt, cheap), "AHC: Hold until 15:00 (list price now 50s44c)")
eq("no price", AHC.Line("sell", nil, 113, fmt, nil), "AHC: Sell")
eq("nothing at all", AHC.Line(nil, nil, nil, fmt, nil), nil)

local now = 1000000
local data = {generated = now, prices = {[1] = {[113] = {p = 5}, [116] = {p = 9}}, [2] = {[116] = {p = 7}}}}
local function price(d, id, t, house)
  local e, h = AHC.Price(d, id, t, house)
  return (e and e.p or "nil") .. "@" .. tostring(h)
end
eq("the house asked for", price(data, 1, now, 116), "9@116")
eq("horde first", price(data, 1, now), "5@113")
eq("else blackwater", price(data, 2, now), "7@116")
eq("not priced on that house", price(data, 2, now, 113), "nil@nil")
eq("unknown item", price(data, 3, now), "nil@nil")
eq("stale", price(data, 1, now + 6 * 3600 + 1), "nil@nil")
eq("old data file", price({generated = now, items = {}}, 1, now), "nil@nil")
eq("no data", price(nil, 1, now), "nil@nil")

if failures > 0 then print(failures .. " failed"); os.exit(1) end
print("ok")
