-- Plain Lua tests for the addon's decision: lua addon/AHC/test/decide_test.lua (from the repo root).
local dir = arg[0]:match("^(.*)/test/[^/]+$") or "addon/AHC"
dofile(dir .. "/Decide.lua")

local failures = 0
local function eq(name, got, want)
  if got ~= want then
    failures = failures + 1
    print(("FAIL %s: got %s, want %s"):format(name, tostring(got), tostring(want)))
  end
end

local H = 3600
local start = 1000 * H
local function data(f, s)
  return {
    v = 1, generated = start, start = start,
    cut = {[113] = 0.05, [116] = 0.15},
    items = {
      [1] = {best = 113, h = {[113] = {f = f or 1000, d = 0, w = 43200, s = s or ("HHS" .. ("H"):rep(45))}}},
      [2] = {best = 116, h = {[116] = {f = 1000, d = 0, w = 43200, s = ("S"):rep(48)}}},
    },
  }
end

local v, u, h = AHC.Decide(data(), 1, start, nil)
eq("hour 0 holds", v, "hold"); eq("hold until the S hour", u, start + 2 * H); eq("house", h, 113)
v, u = AHC.Decide(data(), 1, start + 2 * H, nil)
eq("S hour sells", v, "sell"); eq("no until on sell", u, nil)

local now = start
v = AHC.Decide(data(), 1, now, {price = 900, time = now - 50000})
eq("past the window sells", v, "sell")
v = AHC.Decide(data(), 1, now, {price = 1, time = now - 30 * 86400})
eq("weeks-old purchase sells", v, "sell")

-- At the S hour, 1000 × 0.95 = 950 net is under the 990 paid: hold to the next S or the window end.
now = start + 2 * H
v, u = AHC.Decide(data(), 1, now, {price = 990, time = now})
eq("under cost holds", v, "hold"); eq("until the window ends (no later S)", u, now + 43200)
-- Only a new floor can change an under-cost answer, so it holds to the window's end, not to an
-- "S" hour that would just roll forward an hour at a time.
v, u = AHC.Decide(data(nil, ("S"):rep(48)), 1, now, {price = 990, time = now})
eq("under cost on an all-S schedule holds to the window end", u, now + 43200)
-- A schedule hold never promises a time past the window: it would say Sell before then.
v, u = AHC.Decide(data(nil, ("H"):rep(20) .. ("S"):rep(28)), 1, start, {price = 1, time = start - 40000})
eq("schedule hold within the window", v, "hold"); eq("capped at the window end", u, start - 40000 + 43200)
v = AHC.Decide(data(0), 1, now, {price = 990, time = now})
eq("nothing listed skips the cost check", v, "sell")

-- With a list price, that is what the cost is judged at: never "Sell, list at" a loss.
local function priced(f, entry)
  local d = data(f)
  d.prices = {[1] = {[113] = entry}}
  return d
end
local paid = {price = 990, time = now}
v, u = AHC.Decide(priced(3900, {p = 880, c = 3900, u = 800}), 1, now, paid)
eq("cheapest far over usual, list price under cost: hold", v, "hold"); eq("to the window end", u, now + 43200)
eq("none listed, usual price under cost: hold", (AHC.Decide(priced(0, {p = 800, u = 800}), 1, now, paid)), "hold")
eq("list price over cost: sell", (AHC.Decide(priced(3900, {p = 2200, c = 3900, u = 2000}), 1, now, paid)), "sell")

eq("stale data", (AHC.Decide(data(), 1, start + 6 * H + 1, nil)), nil)
local d = data(); d.generated = start + 2 * H; d.start = start - 47 * H
eq("schedule ran out", (AHC.Decide(d, 1, start + 2 * H, nil)), nil)
eq("unknown item", (AHC.Decide(data(), 99, start, nil)), nil)
eq("no data file", (AHC.Decide(nil, 1, start, nil)), nil)

local fmt = function(t) return "15:00" end
eq("sell line", AHC.Line("sell", nil, 113, fmt), "AHC: Sell")
eq("hold line on Blackwater", AHC.Line("hold", start, 116, fmt), "AHC: Hold until 15:00 on Blackwater")
eq("sell line on Blackwater", AHC.Line("sell", nil, 116, fmt), "AHC: Sell on Blackwater")
eq("no line", AHC.Line(nil, nil, nil, fmt), nil)

if failures > 0 then
  print(failures .. " failed"); os.exit(1)
end
print("ok")
